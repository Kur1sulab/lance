package fact

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// helper：造一份带真实文件证据的事实。
func factWithFile(t *testing.T, g *Graph, id string, lvl Level) {
	t.Helper()
	dir := t.TempDir()
	p := filepath.Join(dir, "body.txt")
	body := []byte("HTTP/1.1 200 OK\n\n{\"data\":[{\"id\":1}]}")
	if err := os.WriteFile(p, body, 0o600); err != nil {
		t.Fatal(err)
	}
	err := g.Add(Fact{
		ID: id, Target: "10.0.0.1", Claim: "接口返回了数据",
		Source: "scan_fuzz:10.0.0.1",
		Evidence: []Evidence{{
			Kind: "http-response", Ref: p, SHA256: Sum(body), Level: lvl,
		}},
	})
	if err != nil {
		t.Fatalf("登记事实失败: %v", err)
	}
}

func gateCode(t *testing.T, err error) string {
	t.Helper()
	var ge *GateError
	if !errors.As(err, &ge) {
		t.Fatalf("期望 *GateError，实际 %T: %v", err, err)
	}
	return ge.Code
}

// 等级由证据推出来，不接受自己声明 —— 人写的等级永远比证据乐观。
func TestLevelComesFromEvidence(t *testing.T) {
	g := New()
	dir := t.TempDir()
	p := filepath.Join(dir, "a.txt")
	body := []byte("version: 2.4.0")
	os.WriteFile(p, body, 0o600)
	err := g.Add(Fact{
		ID: "F1", Claim: "版本号泄露", Level: LevelL3, // 自己说 L3
		Evidence: []Evidence{{Kind: "tool-output", Ref: p, SHA256: Sum(body), Level: LevelL1}},
	})
	if err != nil {
		t.Fatal(err)
	}
	got, _ := g.Get("F1")
	if got.Level != LevelL1 {
		t.Fatalf("事实等级 = %s，应该由证据推出 L1，而不是自报的 L3", got.Level)
	}
}

// 核心用例：存在性证据不许支撑「拿到真实数据」的结论。
func TestGateRejectsLevelInflation(t *testing.T) {
	g := New()
	factWithFile(t, g, "F1", LevelL1) // 证据只支撑 L1

	err := g.Admit(Conclusion{
		Intent: "F1", Closed: true, Level: LevelL2,
		FactIDs: []string{"F1"}, Text: "确认数据泄露",
	})
	if err == nil {
		t.Fatal("L1 证据支撑 L2 结论应该被拒")
	}
	if code := gateCode(t, err); code != CodeLevelInflated {
		t.Fatalf("拒绝码 = %s，期望 %s", code, CodeLevelInflated)
	}
	// 同一份证据支撑 L1 结论必须放行，否则闸门就成了绊脚石。
	if err := g.Admit(Conclusion{
		Intent: "F1", Closed: true, Level: LevelL1,
		FactIDs: []string{"F1"}, Text: "确认接口存在",
	}); err != nil {
		t.Fatalf("L1 结论配 L1 证据应该放行: %v", err)
	}
}

// 引用不存在的事实 —— 幻觉最常见的形态，必须整批拒。
func TestGateRejectsUnknownFact(t *testing.T) {
	g := New()
	factWithFile(t, g, "F1", LevelL1)
	err := g.Admit(Conclusion{
		Intent: "F1", Closed: true, Level: LevelL1,
		FactIDs: []string{"F1", "F9-编造的"}, Text: "x",
	})
	if err == nil || gateCode(t, err) != CodeUnknownFact {
		t.Fatalf("引用不存在的事实应该被拒，实际: %v", err)
	}
}

// 证据文件被改过 / 没了，都不能算可复核。
func TestGateRejectsTamperedEvidence(t *testing.T) {
	g := New()
	dir := t.TempDir()
	p := filepath.Join(dir, "body.txt")
	body := []byte("original")
	os.WriteFile(p, body, 0o600)
	g.Add(Fact{ID: "F1", Claim: "响应体", Source: "s",
		Evidence: []Evidence{{Kind: "http-response", Ref: p, SHA256: Sum(body), Level: LevelL2}}})

	// 篡改内容
	os.WriteFile(p, []byte("tampered"), 0o600)
	err := g.Admit(Conclusion{Intent: "F1", Closed: true, Level: LevelL2,
		FactIDs: []string{"F1"}, Text: "x"})
	if err == nil || gateCode(t, err) != CodeUnverifiable {
		t.Fatalf("证据被改过应该被拒，实际: %v", err)
	}

	// 文件消失
	os.Remove(p)
	err = g.Admit(Conclusion{Intent: "F1", Closed: true, Level: LevelL2,
		FactIDs: []string{"F1"}, Text: "x"})
	if err == nil || gateCode(t, err) != CodeUnverifiable {
		t.Fatalf("证据文件没了应该被拒，实际: %v", err)
	}
}

// 一个意图只能关一次：重复关闭说明编排在打圈。
func TestCloseOnceOnly(t *testing.T) {
	g := New()
	factWithFile(t, g, "F1", LevelL1)
	c := Conclusion{Intent: "F1", Closed: true, Level: LevelL1,
		FactIDs: []string{"F1"}, Text: "确认存在"}
	if err := g.Close(c); err != nil {
		t.Fatal(err)
	}
	c.Text = "第二次"
	err := g.Close(c)
	if err == nil || gateCode(t, err) != CodeAlreadyClosed {
		t.Fatalf("重复关闭应该被拒，实际: %v", err)
	}
	if open, closed, _ := g.Stats(); open != 0 || closed != 1 {
		t.Fatalf("统计 open=%d closed=%d", open, closed)
	}
}

// L3（拿到内部权限）必须有人点头。
func TestL3NeedsConfirmation(t *testing.T) {
	g := New()
	factWithFile(t, g, "F1", LevelL3)
	c := Conclusion{Intent: "F1", Closed: true, Level: LevelL3,
		FactIDs: []string{"F1"}, Text: "拿到权限"}
	if err := g.Admit(c); err == nil || gateCode(t, err) != CodeNeedConfirm {
		t.Fatalf("L3 无确认应该被拒，实际: %v", err)
	}
	c.Confirmed = true
	if err := g.Admit(c); err != nil {
		t.Fatalf("确认后应该放行: %v", err)
	}
}

// 没有证据的节点不许用来闭合。
func TestNoEvidenceNoClose(t *testing.T) {
	g := New()
	g.Add(Fact{ID: "F1", Claim: "只是猜测", Source: "brain"})
	err := g.Admit(Conclusion{Intent: "F1", Closed: true, Level: LevelL1,
		FactIDs: []string{"F1"}, Text: "x"})
	if err == nil || gateCode(t, err) != CodeNoEvidence {
		t.Fatalf("无证据闭合应该被拒，实际: %v", err)
	}
	// 不主张闭合（只是提出来待查）则放行 —— 猜想本身不是罪。
	if err := g.Admit(Conclusion{Intent: "F1", Closed: false,
		FactIDs: []string{"F1"}, Text: "待验证"}); err != nil {
		t.Fatalf("未闭合的待验证项应该放行: %v", err)
	}
}

// 空引用集等于没证据。
func TestEmptyFactIDs(t *testing.T) {
	g := New()
	factWithFile(t, g, "F1", LevelL1)
	err := g.Admit(Conclusion{Intent: "F1", Closed: true, Level: LevelL1, Text: "空口"})
	if err == nil || gateCode(t, err) != CodeNoEvidence {
		t.Fatalf("空 fact_ids 应该被拒，实际: %v", err)
	}
}

// 意图 ID 必须真实存在，凭空指一个不行。
func TestBadIntent(t *testing.T) {
	g := New()
	if err := g.Admit(Conclusion{Intent: "", Closed: true, Level: LevelL1,
		FactIDs: []string{"F1"}}); err == nil || gateCode(t, err) != CodeBadIntent {
		t.Fatalf("空意图应该被拒")
	}
	factWithFile(t, g, "F1", LevelL1)
	if err := g.Admit(Conclusion{Intent: "nope", Closed: true, Level: LevelL1,
		FactIDs: []string{"F1"}}); err == nil || gateCode(t, err) != CodeBadIntent {
		t.Fatalf("不存在的意图应该被拒")
	}
}

// blocked 是「打不动」的显式状态，不能反手当成功闭合。
func TestBlockedCannotClose(t *testing.T) {
	g := New()
	factWithFile(t, g, "F1", LevelL1)
	if err := g.Block("F1", "缺账号"); err != nil {
		t.Fatal(err)
	}
	err := g.Admit(Conclusion{Intent: "F1", Closed: true, Level: LevelL1,
		FactIDs: []string{"F1"}, Text: "x"})
	if err == nil || gateCode(t, err) != CodeBadIntent {
		t.Fatalf("blocked 后不该能闭合，实际: %v", err)
	}
	if _, _, blocked := g.Stats(); blocked != 1 {
		t.Fatalf("blocked 计数 = %d", blocked)
	}
}

// 重复 ID 会抹掉已有证据链，必须拒。
func TestDuplicateIDRejected(t *testing.T) {
	g := New()
	factWithFile(t, g, "F1", LevelL1)
	err := g.Add(Fact{ID: "F1", Claim: "另一个说法"})
	if err == nil || !strings.Contains(err.Error(), "不允许覆盖") {
		t.Fatalf("重复 ID 应该被拒，实际: %v", err)
	}
	got, _ := g.Get("F1")
	if got.Claim != "接口返回了数据" {
		t.Fatal("原有事实被覆盖了")
	}
}

// Open() 按证据强度降序排列：先啃有料的。
func TestOpenSortedByLevel(t *testing.T) {
	g := New()
	factWithFile(t, g, "LOW", LevelL1)
	factWithFile(t, g, "HIGH", LevelL3)
	factWithFile(t, g, "MID", LevelL2)
	order := g.Open()
	want := []string{"HIGH", "MID", "LOW"}
	if len(order) != 3 {
		t.Fatalf("open 数 = %d", len(order))
	}
	for i := range want {
		if order[i] != want[i] {
			t.Fatalf("排序 = %v，期望 %v", order, want)
		}
	}
}

// 内联短证据（不落盘）也要能复核。
func TestInlineEvidence(t *testing.T) {
	g := New()
	raw := "nmap: 22/tcp open"
	g.Add(Fact{ID: "F1", Claim: "22 端口开放", Source: "recon_port:x",
		Evidence: []Evidence{{Kind: "tool-output", Raw: raw, SHA256: Sum([]byte(raw)), Level: LevelL1}}})
	if err := g.Admit(Conclusion{Intent: "F1", Closed: true, Level: LevelL1,
		FactIDs: []string{"F1"}, Text: "确认开放"}); err != nil {
		t.Fatalf("内联证据应该可复核: %v", err)
	}
}

// 缺 sha256 的证据直接判不可复核。
func TestEvidenceWithoutDigest(t *testing.T) {
	err := Evidence{Kind: "note", Raw: "x"}.Verify()
	if err == nil || !strings.Contains(err.Error(), "sha256") {
		t.Fatalf("没有摘要应该被拒，实际: %v", err)
	}
}

// 账本要跨运行存活 —— 状态不跨会话正是这类工具最常见的失效方式。
func TestSaveLoadRoundTrip(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "sub", "facts.json") // 目录不存在也要能建
	g := New()
	factWithFile(t, g, "F1", LevelL2)
	g.Add(Fact{ID: "F2", Claim: "缺账号", Source: "brain"})
	if err := g.Block("F2", "缺账号"); err != nil {
		t.Fatal(err)
	}
	if err := g.Save(path); err != nil {
		t.Fatalf("保存失败: %v", err)
	}

	g2, err := Load(path)
	if err != nil {
		t.Fatalf("读取失败: %v", err)
	}
	if g2.Len() != 2 {
		t.Fatalf("恢复 %d 条，期望 2 条", g2.Len())
	}
	f1, ok := g2.Get("F1")
	if !ok || f1.Level != LevelL2 || len(f1.Evidence) != 1 {
		t.Fatalf("F1 恢复不完整: %+v", f1)
	}
	open, _, blocked := g2.Stats()
	if open != 1 || blocked != 1 {
		t.Fatalf("状态没恢复：open=%d blocked=%d", open, blocked)
	}
}

// 账本里自报的等级不算数，恢复时按证据重算 —— 手改 json 提不了级。
func TestLoadRecomputesLevel(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "facts.json")
	raw := "tool: 22 open"
	sum := Sum([]byte(raw))
	body := `{"version":1,"facts":[{"id":"F1","claim":"x","state":"open","level":"L3",
	  "evidence":[{"kind":"tool-output","raw":"` + raw + `","sha256":"` + sum + `","level":"L1"}]}]}`
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	g, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	f, _ := g.Get("F1")
	if f.Level != LevelL1 {
		t.Fatalf("等级 = %s，手改成 L3 不该生效", f.Level)
	}
}

// 账本损坏必须报错，不能默默当空图重写。
func TestLoadCorruptFails(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "facts.json")
	os.WriteFile(path, []byte("{not json"), 0o600)
	if _, err := Load(path); err == nil {
		t.Fatal("损坏的账本应该报错")
	}
	// 不存在的文件当空图（首次运行）。
	g, err := Load(filepath.Join(dir, "missing.json"))
	if err != nil || g.Len() != 0 {
		t.Fatalf("缺失文件应该返回空图，实际 err=%v len=%d", err, g.Len())
	}
}
