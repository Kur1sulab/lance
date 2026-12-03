package sapper

import (
	"fmt"
	"strings"
)

// Claim 是一条「主张」：某个目标上存在某个类别的漏洞/弱点。验证阶梯要判四关——
// 凭据、复现、独立、范围。LLM 自证不算成功（调研 P1）。
type Claim struct {
	IntentID  string `json:"intent_id"`
	FactID    string `json:"fact_id,omitempty"` // 通过后要标记为已验证的事实
	Kind      string `json:"kind"`              // sqli/rce/idor/upload/misconfig/...
	Target    string `json:"target,omitempty"`
	Artifact  string `json:"artifact,omitempty"`  // 证据指针：文件路径 / md5 / URL
	Reproduce string `json:"reproduce,omitempty"` // 可直接重放的命令或原始报文
	Verifier  string `json:"verifier,omitempty"`  // 谁验的（必须不同于产出者）
	Producer  string `json:"producer,omitempty"`  // 谁产出的（默认= intent 的 Origin）
	Note      string `json:"note,omitempty"`
}

// Gate 是四关中的一关。
type Gate struct {
	Name   string `json:"name"`
	Pass   bool   `json:"pass"`
	Code   string `json:"code,omitempty"`
	Detail string `json:"detail,omitempty"`
}

// VerifyResult 是阶梯的总判决。Score 是 0..1 的四关通过率，别把它当概率。
type VerifyResult struct {
	Pass        bool    `json:"pass"`
	Score       float64 `json:"score"`
	Gates       []Gate  `json:"gates"`
	Reason      string  `json:"reason"`
	FactChecked bool    `json:"fact_verified"`
	Coverage    int     `json:"coverage,omitempty"`
}

// Verify 跑四关。任何一关不过，整条主张就只能算「观察」，不能进发现列表。
func (s *State) Verify(c Claim) VerifyResult {
	s.Counters.VerifyCalls++
	res := VerifyResult{}
	it := s.IntentByID(c.IntentID)
	producer := strings.TrimSpace(c.Producer)
	if producer == "" && it != nil {
		producer = it.Origin
	}
	if producer == "" {
		producer = "planner"
	}

	// 关 1：证据凭据（artifact）。必须是可复查的指针，不能是「我看到了」。
	art := strings.TrimSpace(c.Artifact)
	artifactOK := len(art) >= 8 && looksLikeEvidencePointer(art)
	res.Gates = append(res.Gates, Gate{Name: "artifact", Pass: artifactOK, Code: pick(!artifactOK, "artifact_missing", ""),
		Detail: pick(artifactOK, "证据指针: "+truncate(art, 80), "缺少可复查证据指针（路径/md5/URL）")})

	// 关 2：可复现（reproduce）。命令或原始报文，别人能照着打一遍。
	rep := strings.TrimSpace(c.Reproduce)
	reproOK := len(rep) >= 20
	res.Gates = append(res.Gates, Gate{Name: "reproduce", Pass: reproOK, Code: pick(!reproOK, "reproduce_missing", ""),
		Detail: pick(reproOK, "复现片段 "+fmt.Sprint(len(rep))+" 字符", "复现片段过短：至少给一条命令或一段原始报文")})

	// 关 3：独立性。自己验自己不算验证。
	verifier := strings.TrimSpace(c.Verifier)
	indepOK := verifier != "" && !strings.EqualFold(verifier, producer)
	res.Gates = append(res.Gates, Gate{Name: "independent", Pass: indepOK, Code: pick(!indepOK, "not_independent", ""),
		Detail: pick(indepOK, "验证者 "+verifier+" ≠ 产出者 "+producer, "验证者缺失或与产出者相同："+producer)})

	// 关 4：范围。目标必须在授权主机列表内（未声明范围则跳过，但要在详情里说明）。
	scopeOK, scopeDetail := true, "未声明授权范围，跳过范围校验"
	if s.Policy.RequireScopeCheck && len(s.Hosts) > 0 {
		scopeOK = false
		tgt := strings.ToLower(strings.TrimSpace(c.Target))
		for _, h := range s.Hosts {
			h = strings.ToLower(strings.TrimSpace(h))
			if h == "" {
				continue
			}
			if tgt == h || strings.HasSuffix(tgt, "."+h) || strings.Contains(tgt, h) {
				scopeOK = true
				break
			}
		}
		scopeDetail = pick(scopeOK, "目标在授权范围内: "+c.Target,
			"目标不在授权范围: "+c.Target+"（允许: "+strings.Join(s.Hosts, ", ")+"）")
	}
	res.Gates = append(res.Gates, Gate{Name: "scope", Pass: scopeOK, Code: pick(!scopeOK, "out_of_scope", ""), Detail: scopeDetail})

	passed := 0
	for _, g := range res.Gates {
		if g.Pass {
			passed++
		}
	}
	res.Score = float64(passed) / float64(len(res.Gates))
	res.Pass = passed == len(res.Gates)
	if res.Pass {
		s.Counters.VerifyPassed++
		// 通过后：把对应事实标成已验证，并给覆盖轴加一条独立证据。
		if c.FactID != "" {
			if f := s.FactByID(c.FactID); f != nil {
				f.Verified = true
				res.FactChecked = true
			}
		}
		if it != nil {
			it.Updated = now()
		}
		res.Coverage = s.MarkCoverage(c.Kind, art+"|"+rep)
		res.Reason = "四关全过"
		s.addTrace(Trace{Event: "verify", Intent: c.IntentID, Fact: c.FactID, Code: "pass",
			Detail: fmt.Sprintf("%s @ %s", c.Kind, c.Target)})
	} else {
		var failed []string
		for _, g := range res.Gates {
			if !g.Pass {
				failed = append(failed, g.Name)
			}
		}
		res.Reason = "未过关: " + strings.Join(failed, ", ")
		s.addTrace(Trace{Event: "verify", Intent: c.IntentID, Fact: c.FactID, Code: "fail", Detail: res.Reason})
	}
	return res
}

// VerifiedIntents 是给 intent 打标记的钩子；当前不写额外字段，保留扩展点。
func (i *Intent) VerifiedIntents() {}

func pick(cond bool, a, b string) string {
	if cond {
		return a
	}
	return b
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}

// looksLikeEvidencePointer 判断一段字符串像不像证据指针：
// 路径、URL、md5/sha 十六进制、或显式的 md5:/sha256: 前缀。
func looksLikeEvidencePointer(s string) bool {
	if strings.Contains(s, "://") || strings.Contains(s, "/") || strings.Contains(s, "\\") {
		return true
	}
	low := strings.ToLower(s)
	if strings.HasPrefix(low, "md5:") || strings.HasPrefix(low, "sha256:") || strings.HasPrefix(low, "file:") {
		return true
	}
	hexCount := 0
	for _, r := range low {
		switch {
		case r >= '0' && r <= '9', r >= 'a' && r <= 'f':
			hexCount++
		case r == ' ' || r == '-' || r == ':':
			// 允许分隔符
		default:
			return false
		}
	}
	return hexCount >= 16
}
