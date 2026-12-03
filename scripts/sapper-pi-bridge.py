#!/usr/bin/env python3
"""sapper-pi-bridge —— 引擎 = sapper 事实图，执行 = pi CLI。

这条桥把「谁来想、谁来干、谁记账」拆干净：

    sapper（控制面）            桥                   pi（执行器）
    事实/意图/闸门/三振   ←→   本脚本    ←→   pi -p "<prompt>"

一轮 = 一次 pi 调用。两种角色轮流用：
  · PLAN   前沿空了 → 让 pi 依据「已确认事实 + 目标」提意图（提案必须过闸门）
  · EXEC   前沿有货   → 让 pi 执行一条意图，交回事实/结论（可附主张 claim 走验证四关）

所有状态外化在平台里（ARTEX 探索图 + data/sapper/<task>.json），pi 用 --no-session，
所以「换模型、换机器、重启」都不丢进度。

用法：
  python3 scripts/sapper-pi-bridge.py --task 1 --rounds 6
  python3 scripts/sapper-pi-bridge.py --task 1 --goal "对 http://x 做授权测试" --model opencode-go/deepseek-v4.1-flash
"""
from __future__ import annotations

import argparse
import json
import os
import re
import subprocess
import sys
import time
import urllib.error
import urllib.request
from datetime import datetime

LANE = "http://127.0.0.1:8790"


def now() -> str:
    return datetime.now().strftime("%H:%M:%S")


def log(msg: str) -> None:
    print(f"[{now()}] {msg}", flush=True)


def api(method: str, path: str, token: str, body: dict | None = None, timeout: int = 60) -> dict:
    data = json.dumps(body).encode() if body is not None else None
    req = urllib.request.Request(LANE + path, data=data, method=method)
    req.add_header("Authorization", f"Bearer {token}")
    if data:
        req.add_header("Content-Type", "application/json")
    # 平台重启（改前端/换二进制）会让连接瞬间被拒；重试三次再报错，
    # 免得「正在跑的一轮」因为一次 deploy 就整条桥退出。
    for attempt in range(3):
        try:
            with urllib.request.urlopen(req, timeout=timeout) as r:
                raw = r.read()
                return json.loads(raw) if raw else {}
        except urllib.error.HTTPError as e:
            detail = e.read().decode("utf-8", "replace")[:400]
            raise RuntimeError(f"{method} {path} -> {e.code}: {detail}") from None
        except urllib.error.URLError as e:
            if attempt == 2:
                raise RuntimeError(f"{method} {path} 连不上平台：{e}") from None
            log(f"  … 平台暂时连不上（{e.reason}），5s 后重试")
            time.sleep(5)


def login() -> str:
    pw_file = os.path.expanduser("~/.lance-local-admin.pw")
    pw = open(pw_file).read().strip()
    req = urllib.request.Request(
        LANE + "/api/auth/login",
        data=json.dumps({"username": "Lance", "password": pw}).encode(),
        method="POST",
    )
    req.add_header("Content-Type", "application/json")
    with urllib.request.urlopen(req, timeout=30) as r:
        return json.loads(r.read())["token"]


# ------------------------------------------------------------------ pi 调用
JSON_FENCE = re.compile(r"```(?:json)?\s*(\{.*?\})\s*```", re.S)


def extract_json(text: str) -> dict:
    """从 pi 的输出里挖出唯一的那份 JSON。优先 fenced block，其次最后一段平衡花括号。"""
    m = JSON_FENCE.search(text)
    if m:
        return json.loads(m.group(1))
    # 退路：从后往前找能解析的最外层对象
    for start in range(len(text)):
        if text[start] != "{":
            continue
        depth = 0
        for i in range(start, len(text)):
            if text[i] == "{":
                depth += 1
            elif text[i] == "}":
                depth -= 1
                if depth == 0:
                    try:
                        return json.loads(text[start : i + 1])
                    except json.JSONDecodeError:
                        break
    raise ValueError(f"pi 输出里没有可解析的 JSON：{text[:300]}")


def run_pi(prompt: str, workdir: str, model: str | None, timeout: int, dry: bool) -> tuple[str, float]:
    os.makedirs(workdir, exist_ok=True)
    cmd = ["pi", "-p", "--no-session", prompt]
    if model:
        cmd = ["pi", "-p", "--no-session", "--model", model, prompt]
    if dry:
        return json.dumps({"intents": []}), 0.0
    t0 = time.time()
    proc = subprocess.run(
        cmd,
        cwd=workdir,
        capture_output=True,
        text=True,
        timeout=timeout,
        env={**os.environ, "NO_COLOR": "1"},
    )
    dt = time.time() - t0
    if proc.returncode != 0:
        raise RuntimeError(f"pi 退出码 {proc.returncode}：{(proc.stderr or proc.stdout)[-400:]}")
    return proc.stdout, dt


# ------------------------------------------------------------------ 提示词
PLAN_SYS = """你是渗透测试的规划者。你唯一的工作是【提案】——不是执行。
规则（违反任何一条，你的提案会被控制面拒绝）：
1. 只提「前置事实已经存在」的方向。facts 列表里没有的前置，写进去必被拒。
2. 攻击类方向（family=auth/web/inject/post/cred/pivot）必须给 hypothesis / expected / abandon_if 三件套。
3. 同一族被三振后会整族禁用，不要把侦察方向标成 inject。
4. 只输出 JSON，不要解释。格式：
{"intents":[{"desc":"一句话做什么+为什么","family":"recon|auth|web|inject|post|cred|pivot","pre":["f1"],"hypothesis":"...","expected":"...","abandon_if":"...","gain":5}]}
最多 3 条。没有新方向就输出 {"intents":[]}。"""

EXEC_SYS = """你是渗透测试的执行者。你拿到一条【意图】和它依赖的【事实】，用你的工具真跑一遍。
规则：
1. 只做这一条意图，不要自己扩展新方向。
2. 事实必须来自工具真实输出；没跑通就如实报 failure，不许编。
3. 一条意图通常只产出一条事实（把多个观察汇总成一条）。
4. 最后只输出 JSON，不要解释。格式：
{"outcome":"success|failure|blocked","detail":"一句话结果",
 "facts":[{"kind":"host|service|vuln|cred|loot|finding","summary":"一句话结论","detail":"细节","evidence":"命令+关键输出行"}],
 "claim":null}
claim 只有在你确认拿到漏洞时才给，且四关证据要齐：
{"kind":"sqli|rce|idor|upload|misconfig|auth","target":"主机/URL","artifact":"证据文件路径或md5","reproduce":"可直接重放的命令或原始报文"}"""


def norm_pre(ids) -> list[str]:
    """把 pi 随手写的 f012 / 12 归一成投影里的 f12。
    两种 id 空间本就不同（sidecar 是 f001，投影是 f<节点号>），不归一会让
    闸门误判「前置事实不存在」——闸门没错，是提案侧的 id 没对齐。"""
    out = []
    for raw in ids or []:
        m = re.fullmatch(r"f?0*(\d+)", str(raw).strip(), re.I)
        if m:
            out.append("f" + m.group(1))
    return out


def facts_digest(state: dict, limit: int = 40) -> str:
    rows = []
    for f in state.get("graph", {}).get("facts", [])[:limit]:
        rows.append(f"- {f['id']} [{f.get('kind')}] {f.get('title') or ''}")
    return "\n".join(rows) or "（还没有任何事实）"


# ------------------------------------------------------------------ 主循环
def main() -> int:
    ap = argparse.ArgumentParser()
    ap.add_argument("--task", required=True, help="ARTEX 任务 id（也是 sapper scope）")
    ap.add_argument("--goal", default="", help="本次交战目标（写进规划提示）")
    ap.add_argument("--rounds", type=int, default=6)
    ap.add_argument("--model", default=None, help="传给 pi 的 --model；留空用 pi 默认")
    ap.add_argument("--timeout", type=int, default=420, help="单次 pi 调用超时秒数")
    ap.add_argument("--workdir", default="")
    ap.add_argument("--dry", action="store_true", help="不真调 pi（联调用）")
    args = ap.parse_args()

    workdir = args.workdir or os.path.expanduser(f"~/sapper-pi-runs/task-{args.task}")
    os.makedirs(workdir, exist_ok=True)
    token = login()
    log(f"登录成功；task={args.task} workdir={workdir} model={args.model or 'pi 默认'}")

    state = api("GET", f"/api/sapper/state?task={args.task}", token)
    goal = args.goal or state.get("goal") or ""
    log(f"目标：{goal[:120]}")

    for rnd in range(1, args.rounds + 1):
        state = api("GET", f"/api/sapper/state?task={args.task}", token)
        ready = state.get("frontier", {}).get("ready", [])
        conv = state.get("convergence", {})
        # 只有「声明了覆盖类别且全部达标」才算真收敛。没声明类别的空前沿只是
        # 「还没想出下一步」，应该回 PLAN，而不是收工（否则第一轮就停）。
        if conv.get("converged") and conv.get("coverage"):
            log(f"✅ 已收敛：{conv.get('reason')}")
            return 0
        log(f"—— 第 {rnd}/{args.rounds} 轮：前沿 {len(ready)} 条，事实 {len(state.get('graph', {}).get('facts', []))} 条")

        if not ready:
            # PLAN：让 pi 提案，闸门决定放不放
            prompt = (
                f"{PLAN_SYS}\n\n目标：{goal}\n\n已确认事实（只能当前置用这些）：\n{facts_digest(state)}\n\n"
                "现在提 1-3 条下一步方向。"
            )
            log("  ↳ PLAN：让 pi 提案…")
            try:
                out, dt = run_pi(prompt, workdir, args.model, args.timeout, args.dry)
                plan = extract_json(out)
            except Exception as e:  # noqa: BLE001
                log(f"  ✗ PLAN 失败：{e}")
                return 1
            intents = plan.get("intents", [])[:3]
            if not intents:
                log("  ✓ pi 判断没有新方向（前沿空、无提案）→ 收工")
                return 0
            for p in intents:
                try:
                    res = api("POST", "/api/sapper/intent", token, {
                        "task": args.task, "desc": p.get("desc", ""), "family": p.get("family", "recon"),
                        "pre": norm_pre(p.get("pre")), "hypothesis": p.get("hypothesis", ""),
                        "expected": p.get("expected", ""), "abandon_if": p.get("abandon_if", ""),
                        "gain": p.get("gain", 3), "origin": "pi",
                    })
                    v = res.get("verdict", {})
                    if v.get("allow"):
                        log(f"  ✓ 放行 {v.get('intent_id')} · {p.get('desc', '')[:60]}  ({dt:.0f}s)")
                    else:
                        log(f"  ✗ 拒绝 [{v.get('code')}] {v.get('reason', '')[:80]}")
                except Exception as e:  # noqa: BLE001
                    log(f"  ✗ 提案失败：{e}")
            continue

        it = ready[0]
        facts_for_prompt = []
        for fid in it.get("pre", []):
            for f in state.get("graph", {}).get("facts", []):
                if f["id"] == fid:
                    facts_for_prompt.append(f"- {f['id']} [{f.get('kind')}] {f.get('title')}\n  证据: {f.get('evidence') or '—'}")
        prompt = (
            f"{EXEC_SYS}\n\n目标：{goal}\n\n本次意图 [{it['id']}] family={it.get('family')}：{it.get('desc')}\n"
            f"假设：{it.get('hypothesis') or '—'}\n期望观察：{it.get('expected') or '—'}\n放弃条件：{it.get('abandon_if') or '—'}\n\n"
            f"依赖事实：\n" + ("\n".join(facts_for_prompt) or "（无）") + f"\n\n证据目录：{workdir}/evidence（需要时自己建）"
        )
        log(f"  ↳ EXEC {it['id']}：{it.get('desc', '')[:70]}")
        try:
            out, dt = run_pi(prompt, workdir, args.model, args.timeout, args.dry)
            res = extract_json(out)
        except Exception as e:  # noqa: BLE001
            log(f"  ✗ 执行失败：{e}")
            api("POST", "/api/sapper/observe", token, {
                "task": args.task, "intent_id": it["id"], "outcome": "failure", "detail": str(e)[:300],
            })
            continue

        facts = res.get("facts") or []
        outcome = res.get("outcome") or ("success" if facts else "failure")
        claim = res.get("claim")

        # 主张先过四关；不过关就按误报记（+2 振）。
        if claim:
            try:
                vr = api("POST", "/api/sapper/verify", token, {
                    "task": args.task, "intent_id": it["id"], "kind": claim.get("kind", "web"),
                    "target": claim.get("target", ""), "artifact": claim.get("artifact", ""),
                    "reproduce": claim.get("reproduce", ""), "verifier": "pi-verifier",
                    "producer": "pi",
                })
                ok = vr.get("result", {}).get("pass")
                log(f"  · 验证四关：{'通过' if ok else '未过 → ' + str(vr.get('result', {}).get('reason'))}")
                if not ok:
                    outcome = "false_claim"
            except Exception as e:  # noqa: BLE001
                log(f"  ✗ 验证调用失败：{e}")

        # 1) 控制面记账（novel / 三振 / 停滞）
        try:
            d = api("POST", "/api/sapper/observe", token, {
                "task": args.task, "intent_id": it["id"], "outcome": outcome,
                "detail": res.get("detail", "")[:300],
                "facts": [{
                    "kind": f.get("kind", "note"), "title": f.get("summary", ""),
                    "evidence": f.get("evidence", ""),
                    "data": {"key": "pi:" + re.sub(r"\W+", "-", (f.get("summary") or "")[:40])},
                } for f in facts],
            })
            dec = d.get("decision", {})
            log(f"  · 记账：{dec.get('outcome')} 新事实 {dec.get('novel_facts')} 振 {dec.get('strikes')}"
                + ("  [放弃]" if dec.get("abandoned") else "") + ("  [族禁用]" if dec.get("family_banned") else ""))
        except Exception as e:  # noqa: BLE001
            log(f"  ✗ 记账失败：{e}")

        # 2) 写回 ARTEX 探索图（原版 UI 立刻能看到），sidecar=false 避免重复计数
        intent_node = int(re.sub(r"\D", "", it["id"]) or 0)
        for f in facts:
            try:
                ing = api("POST", "/api/sapper/ingest", token, {
                    "task": args.task, "kind": f.get("kind", "fact"), "summary": f.get("summary", ""),
                    "detail": f.get("detail", ""), "evidence": f.get("evidence", ""),
                    "confidence": "observed", "intent_id": intent_node, "sidecar": False,
                })
                log(f"  ✓ 事实落图 node={ing.get('node_id')} {f.get('summary', '')[:48]}  ({dt:.0f}s)")
            except Exception as e:  # noqa: BLE001
                log(f"  ✗ 落图失败：{e}")

        if not facts and outcome == "success":
            log("  · 注意：报成功但没交事实 → 控制面按 no_progress 记（防止自述推进）")

    log("达到轮数上限，退出")
    return 0


if __name__ == "__main__":
    sys.exit(main())
