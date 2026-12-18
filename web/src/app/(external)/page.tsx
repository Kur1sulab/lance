"use client";

// 根路径 = 品牌门面（未登录）/ 控制台入口（已登录自动跳）。
//
// Maixu / 脉序 Apple Glass 门面：
//   · 纯色深/浅底，面板半透明 + backdrop-filter blur(20px) + 16px 圆角
//   · 品牌位只用 MAIXU / 脉序 文本字标，不借图形
//   · 静态导出，客户端跳转（不能用 server redirect）
import { useEffect, useState } from "react";
import { useRouter } from "next/navigation";
import Link from "next/link";
import { APP_CONFIG, BRAND, BRAND_DISPLAY } from "@/config/app-config";
import { auth } from "@/lib/auth";

const STEPS = [
  ["01", "定目标", "描述测试对象与要达成什么"],
  ["02", "派意图", "planner 把探索方向写进探索图"],
  ["03", "认领执行", "worker 并发取活，可单条掐停"],
  ["04", "出报告", "只有过验证的发现才归档"],
];

const FAQ = [
  [
    "会自动挑出最优攻击路径吗？",
    "不会。规划者只产出候选意图并给出理由，执行顺序由优先级与你设置的规则决定；没有配置 LLM 时整条链路不出计划。",
  ],
  [
    "误报怎么处理？",
    "发现必须过验证才算确认，验证状态分 verified / refuted / unreproducible。只有 verified 能进报告，报告头部带可重放率与误报率。",
  ],
  [
    "会把目标打挂吗？",
    "拦截规则先于允许规则匹配，命中即禁止测试；资产级与任务级规则都生效，未配置白名单时不启用放行。",
  ],
  [
    "每一步能追吗？",
    "意图、动作、审批、流量都落库。编排层另有 lance-ledger.jsonl，每条动作带 why 与 conf，可离线回放审计。",
  ],
];

const css = `
.lp {
  --lp-gap: clamp(18px, 4vw, 56px);
  min-height: 100vh;
  background: var(--glass-bg);
  color: var(--glass-text);
  background-image: none;
}
.lp a { color: inherit; }

.lp-top {
  position: sticky;
  top: 0;
  z-index: 20;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 20px;
  padding: 16px var(--lp-gap);
  border-bottom: 1px solid var(--glass-line);
  background: var(--glass-panel);
  -webkit-backdrop-filter: blur(20px);
  backdrop-filter: blur(20px);
}
.lp-brand { display: flex; align-items: baseline; gap: 10px; text-decoration: none; }
.lp-brand b { font-size: 13px; font-weight: 700; letter-spacing: .22em; }
.lp-brand span { font-size: 11px; color: var(--glass-muted); letter-spacing: .12em; }
.lp-nav { display: flex; align-items: center; gap: clamp(12px, 2vw, 26px); font-family: var(--font-maixu-mono); font-size: 10.5px; letter-spacing: .14em; text-transform: uppercase; }
.lp-nav a { color: var(--glass-muted); text-decoration: none; }
.lp-nav a:hover { color: var(--glass-text); }
.lp-nav .lp-go { color: var(--glass-accent); border-bottom: 1px solid var(--glass-accent); padding-bottom: 2px; }

.lp-sec { padding: clamp(56px, 8vw, 112px) var(--lp-gap); border-top: 1px solid var(--glass-line); }
.lp-sec:first-of-type { border-top: 0; }
.lp-lab {
  font-family: var(--font-maixu-mono);
  font-size: 10px;
  letter-spacing: .22em;
  text-transform: uppercase;
  color: var(--glass-accent);
  display: inline-flex;
  align-items: center;
  gap: 9px;
}
.lp-h { margin: 18px 0 0; font-size: clamp(26px, 4.6vw, 58px); font-weight: 600; line-height: 1.14; letter-spacing: -.01em; }
.lp-h .lp-dim { color: var(--glass-muted); }
.lp-p { margin: 18px 0 0; font-size: clamp(13.5px, 1.25vw, 15.5px); line-height: 1.9; color: var(--glass-muted); max-width: 46em; }
.lp-p b { color: var(--glass-text); font-weight: 500; }

.lp-two { display: flex; flex-wrap: wrap; gap: clamp(18px, 3vw, 48px); align-items: flex-start; }
.lp-two > .lp-col-lab { flex: 0 0 auto; min-width: 128px; }
.lp-two > .lp-col-body { flex: 1 1 320px; min-width: 0; }

.lp-hero { padding: clamp(48px, 8vw, 104px) var(--lp-gap) clamp(40px, 6vw, 72px); }
.lp-mega { margin: clamp(22px, 3.4vw, 40px) 0 0; font-size: clamp(44px, 12.2vw, 168px); font-weight: 700; line-height: .92; letter-spacing: -.03em; text-transform: uppercase; }
.lp-mega span { display: block; }
.lp-mega .lp-out { color: var(--glass-muted); }
.lp-sub { margin: clamp(20px, 3vw, 32px) 0 0; font-size: clamp(13.5px, 1.4vw, 17px); line-height: 1.85; color: var(--glass-muted); max-width: 40em; }
.lp-cta-row { display: flex; flex-wrap: wrap; align-items: center; gap: 14px; margin-top: clamp(26px, 3.4vw, 38px); }
.lp-cta {
  display: inline-flex; align-items: center; gap: 10px;
  padding: 12px 24px;
  font-family: var(--font-maixu-mono);
  font-size: 11.5px; letter-spacing: .16em; text-transform: uppercase;
  text-decoration: none;
  color: var(--glass-inverse-text);
  background: var(--glass-accent);
  border: 1px solid var(--glass-accent);
  border-radius: var(--radius-control);
}
.lp-cta:hover, .lp-cta:focus-visible { background: var(--glass-accent-hover); border-color: var(--glass-accent-hover); }
.lp-cta-2 { display: inline-flex; align-items: center; gap: 8px; font-family: var(--font-maixu-mono); font-size: 11px; letter-spacing: .16em; text-transform: uppercase; color: var(--glass-muted); text-decoration: none; border-bottom: 1px solid var(--glass-line); padding-bottom: 3px; }
.lp-cta-2:hover { color: var(--glass-text); border-color: var(--glass-line-strong); }

.lp-steps { display: flex; flex-wrap: wrap; border: 1px solid var(--glass-line); border-radius: var(--radius-panel); margin-top: clamp(36px, 5vw, 56px); background: var(--glass-panel); -webkit-backdrop-filter: blur(20px); backdrop-filter: blur(20px); overflow: hidden; }
.lp-step { flex: 1 1 200px; padding: 20px clamp(14px, 2vw, 26px) 22px; border-left: 1px solid var(--glass-line); }
.lp-step:first-child { border-left: 0; }
.lp-step .n { font-family: var(--font-maixu-mono); font-size: 10px; letter-spacing: .2em; color: var(--glass-accent); }
.lp-step h4 { margin: 10px 0 0; font-size: 15px; font-weight: 600; }
.lp-step p { margin: 7px 0 0; font-size: 12.5px; line-height: 1.7; color: var(--glass-muted); }

.lp-rows { display: flex; flex-direction: column; margin-top: clamp(28px, 4vw, 44px); border-top: 1px solid var(--glass-line); }
.lp-row { display: flex; flex-wrap: wrap; gap: clamp(12px, 2.4vw, 40px); padding: clamp(20px, 2.6vw, 30px) 0; border-bottom: 1px solid var(--glass-line); }
.lp-row .k { flex: 0 0 auto; min-width: 132px; padding-left: 13px; position: relative; font-family: var(--font-maixu-mono); font-size: 10.5px; letter-spacing: .18em; text-transform: uppercase; color: var(--glass-accent); }
.lp-row .k::before { content: ""; position: absolute; left: 0; top: 2px; bottom: 2px; width: 2px; background: var(--glass-accent); }
.lp-row .t { flex: 1 1 180px; font-size: clamp(15px, 1.6vw, 19px); font-weight: 500; }
.lp-row .d { flex: 2 1 300px; font-size: 13px; line-height: 1.8; color: var(--glass-muted); }

.lp-faq { margin-top: clamp(28px, 4vw, 44px); border-top: 1px solid var(--glass-line); }
.lp-faq details { border-bottom: 1px solid var(--glass-line); }
.lp-faq summary { display: flex; align-items: flex-start; justify-content: space-between; gap: 20px; padding: 20px 0; cursor: pointer; list-style: none; font-size: clamp(14px, 1.5vw, 17px); font-weight: 500; }
.lp-faq summary::-webkit-details-marker { display: none; }
.lp-faq summary .pm { font-family: var(--font-maixu-mono); font-size: 15px; color: var(--glass-accent); flex: none; }
.lp-faq details[open] summary .pm { transform: rotate(45deg); }
.lp-faq .ans { padding: 0 0 22px; font-size: 13px; line-height: 1.9; color: var(--glass-muted); max-width: 52em; }

.lp-foot { padding: clamp(56px, 8vw, 110px) var(--lp-gap) 34px; border-top: 1px solid var(--glass-line); }
.lp-foot .lp-h { margin-top: 16px; }
.lp-foot-bar { display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: 12px; margin-top: clamp(40px, 6vw, 72px); padding-top: 20px; border-top: 1px solid var(--glass-line); font-family: var(--font-maixu-mono); font-size: 10px; letter-spacing: .16em; text-transform: uppercase; color: var(--glass-muted); }

@media (max-width: 640px) {
  .lp-step { flex: 1 1 100%; border-left: 0; border-top: 1px solid var(--glass-line); }
  .lp-step:first-child { border-top: 0; }
  .lp-row .k { min-width: 100%; }
}
`;

export default function LandingPage() {
  const router = useRouter();
  const [mounted, setMounted] = useState(false);

  useEffect(() => {
    if (auth.getToken()) {
      router.replace("/function/tasks");
      return;
    }
    setMounted(true);
  }, [router]);

  return (
    <div className="lp" style={{ visibility: mounted ? "visible" : "hidden" }}>
      <style>{css}</style>

      <header className="lp-top">
        <Link prefetch={false} href="/" className="lp-brand">
          <b>MAIXU</b>
          <span>脉序 / CONSOLE</span>
        </Link>
        <nav className="lp-nav">
          <a href="#workspace">编排</a>
          <a href="#scenes">两种模式</a>
          <a href="#faq">须知</a>
          <Link prefetch={false} href="/login" className="lp-go">
            进入 ↗
          </Link>
        </nav>
      </header>

      {/* ── HERO ── */}
      <section className="lp-hero">
        <h1 className="lp-mega">
          <span>MAIXU</span>
          <span className="lp-out">脉序</span>
        </h1>
        <p className="lp-sub">
          意图、事实、验证与预算共同决定动作顺序。
          <br />
          规划者发意图，执行者认领，报告者归档——每一步都留痕，每条动作都带理由。
        </p>
        <div className="lp-cta-row">
          <Link prefetch={false} href="/login" className="lp-cta">
            进入控制台 →
          </Link>
          <a href="#workspace" className="lp-cta-2">
            先看看它怎么工作 ↓
          </a>
        </div>

        <div className="lp-steps">
          {STEPS.map(([n, t, d]) => (
            <div className="lp-step" key={n}>
              <div className="n">{n} /</div>
              <h4>{t}</h4>
              <p>{d}</p>
            </div>
          ))}
        </div>
      </section>

      {/* ── RELEASE ── */}
      <section className="lp-sec">
        <div className="lp-two">
          <div className="lp-col-lab">
            <div className="lp-lab">RELEASE / v{APP_CONFIG.version}</div>
          </div>
          <div className="lp-col-body">
            <h2 className="lp-h">
              当前版本。
              <span className="lp-dim">三体各司其职。</span>
            </h2>
            <div className="lp-rows">
              <div className="lp-row">
                <div className="k">01 / planner</div>
                <div className="t">把探索方向写成意图</div>
                <div className="d">读资产图、查已有事实、判目标是否达成，产出带优先级的意图节点；资产变化会唤醒它重新规划。</div>
              </div>
              <div className="lp-row">
                <div className="k">02 / worker</div>
                <div className="t">并发认领，单条可掐停</div>
                <div className="d">N 个执行体从 frontier 取活；纠偏走 steer 队列，下一次工具调用前生效，不用杀进程。</div>
              </div>
              <div className="lp-row">
                <div className="k">03 / reporter</div>
                <div className="t">只归档过验证的发现</div>
                <div className="d">验证状态机拦在报告导出之前，报告头部带可重放率与误报率——数字可查，不接受模型自报。</div>
              </div>
            </div>
          </div>
        </div>
      </section>

      {/* ── WORKSPACE ── */}
      <section className="lp-sec" id="workspace">
        <div className="lp-lab">THE CURRENT WORKSPACE</div>
        <h2 className="lp-h">
          目标进来。<span className="lp-dim">意图出去。</span>
        </h2>
        <p className="lp-p">
          输入只要求两件事：<b>测什么</b>与<b>要拿到什么</b>。剩下的拆解、排期、复验由引擎接手，
          你随时能看到它此刻在第几层、卡在哪、为什么这么走。
        </p>
      </section>

      {/* ── 两种模式 ── */}
      <section className="lp-sec" id="scenes">
        <div className="lp-lab">TWO SCENES. ONE SESSION MODEL.</div>
        <h2 className="lp-h">
          全自动与半自动。<span className="lp-dim">边界清楚。</span>
        </h2>
        <div className="lp-rows">
          <div className="lp-row">
            <div className="k">01 / 你按下才动手</div>
            <div className="t">编排层</div>
            <div className="d">只输出计划：四类动作、参数白名单、每条带 why 与 conf，低于阈值不执行。人不按，它不动。</div>
          </div>
          <div className="lp-row">
            <div className="k">02 / 认领即执行</div>
            <div className="t">平台</div>
            <div className="d">意图被 worker 认领后直接开打，拦截规则、审批闸门与流量录制全程在线。</div>
          </div>
        </div>
      </section>

      {/* ── FAQ ── */}
      <section className="lp-sec" id="faq">
        <div className="lp-lab">BEFORE YOUR NEXT ROUND</div>
        <h2 className="lp-h">开始之前，先了解这些。</h2>
        <div className="lp-faq">
          {FAQ.map(([q, a]) => (
            <details key={q}>
              <summary>
                <span>{q}</span>
                <span className="pm" aria-hidden>
                  +
                </span>
              </summary>
              <div className="ans">{a}</div>
            </details>
          ))}
        </div>
      </section>

      {/* ── 底部 CTA ── */}
      <footer className="lp-foot">
        <div className="lp-lab">MAIXU AUTO / v{APP_CONFIG.version}</div>
        <h2 className="lp-h">下一个目标，按你的意图开始。</h2>
        <div className="lp-cta-row">
          <Link prefetch={false} href="/login" className="lp-cta">
            进入控制台 ↗
          </Link>
        </div>
        <div className="lp-foot-bar">
          <span>
            {BRAND} · {BRAND_DISPLAY} · autonomous penetration system
          </span>
          <span>darwin / arm64 · v{APP_CONFIG.version}</span>
        </div>
      </footer>
    </div>
  );
}