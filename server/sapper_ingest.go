package server

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"

	"github.com/Kur1sulab/lance/db"
	"github.com/Kur1sulab/lance/sapper"
)

// sapperIngest POST /api/sapper/ingest
//
// pi（或任何外部执行器）跑完一步后，把观察到的东西交回平台。这是「执行在 pi、
// 记账在平台」的接缝：
//   - 写进 原生平台 的探索图（exploration_nodes + yields 边），所以原版 UI 的探索图/发现页立刻能看到
//   - 同时写进 sapper 的 sidecar（事实去重、novelty 计数），控制面据此放行后续意图
//
// 刻意不做的事：不替执行器判断真假（那是 Verify 四关的事），不做去重以外的改写。
func (s *Server) sapperIngest(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Task       string `json:"task"`
		Kind       string `json:"kind"` // fact | finding
		Summary    string `json:"summary"`
		Detail     string `json:"detail"`
		Evidence   string `json:"evidence"`
		Confidence string `json:"confidence"`
		IntentNode int64  `json:"intent_id"` // 原生平台 意图节点 id（可选）
		// Sidecar=false：只写 原生平台 探索图，不重复记账到控制面 sidecar。
		// 执行器先 observe（负责 novel/三振计数）再 ingest（负责图）时用它，避免一条事实记两次。
		Sidecar *bool `json:"sidecar,omitempty"`
		// finding 专用
		VulnClass string `json:"vulnclass"`
		Severity  string `json:"severity"`
		Name      string `json:"name"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, 400, "bad json")
		return
	}
	if strings.TrimSpace(req.Summary) == "" {
		writeErr(w, 400, "summary 不能为空")
		return
	}
	t := s.m.ResolveTask(req.Task)
	if t == nil {
		writeErr(w, 404, "task not found")
		return
	}
	kind := db.KindFact
	payload := map[string]any{
		"summary":    req.Summary,
		"detail":     req.Detail,
		"confidence": firstNonEmpty(req.Confidence, "observed"),
	}
	if strings.EqualFold(req.Kind, "finding") {
		kind = db.KindFinding
		// findings 的 payload 形状与 fact 不同（server/dto.go findingFromDB 读这套键）。
		payload = map[string]any{
			"vulnclass": firstNonEmpty(req.VulnClass, "other"),
			"name":      firstNonEmpty(req.Name, req.Summary),
			"severity":  firstNonEmpty(req.Severity, "medium"),
			"summary":   req.Summary,
			"evidence":  map[string]any{"by": "pi", "poc": req.Evidence},
		}
	} else if req.Evidence != "" {
		payload["evidence"] = req.Evidence
	}
	state := "confirmed"
	nodeID, err := t.Store.AddNode(kind, payload, 5, state, "pi", nil)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	if req.IntentNode > 0 {
		// intent --yields--> fact，原版探索图靠这条边把事实挂回意图。
		_ = t.Store.Link(req.IntentNode, db.RelYields, nodeID)
	}
	// sidecar：去重 + novelty 计数（控制面的「推进判据」要用它）。
	writeSidecar := req.Sidecar == nil || *req.Sidecar
	scope := sapperScope(req.Task)
	st, err := sapper.Open("", scope)
	var novel bool
	var factID string
	if err == nil && writeSidecar {
		if g, e := st.LoadOrInit(""); e == nil {
			f, isNew := g.AddFact(sapper.Fact{
				Kind:  kindOfFact(req.Summary),
				Title: req.Summary, Evidence: req.Evidence, Verified: true, By: "pi",
				Data: map[string]string{
					"key":     "node:" + strconv.FormatInt(nodeID, 10),
					"node":    strconv.FormatInt(nodeID, 10),
					"summary": req.Summary,
				},
			})
			novel = isNew
			factID = f.ID
			_ = st.Save(g)
		}
	}
	writeJSON(w, 200, map[string]any{
		"node_id": nodeID, "fact_id": factID, "novel": novel, "kind": kind,
	})
}
