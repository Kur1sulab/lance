package server

import (
	"fmt"
	"testing"

	"github.com/Kur1sulab/lance/sapper"
)

func TestBuildDTOReportsTraceTruncationAndSidecarProvenance(t *testing.T) {
	oldRoot := sapper.DefaultRoot
	t.Cleanup(func() { sapper.DefaultRoot = oldRoot })
	sapper.DefaultRoot = t.TempDir()

	scope := "sapper-truncation-scope"
	store, err := sapper.Open("", scope)
	if err != nil {
		t.Fatalf("open sapper store: %v", err)
	}
	st, err := store.LoadOrInit("")
	if err != nil {
		t.Fatalf("load sapper state: %v", err)
	}
	for i := 0; i < traceTailLimit+5; i++ {
		st.Trace = append(st.Trace, sapper.Trace{
			TS:     fmt.Sprintf("2026-12-04T06:%02d:00Z", i),
			Step:   i,
			Event:  "observe",
			Detail: fmt.Sprintf("event-%02d", i),
		})
	}
	if err := store.Save(st); err != nil {
		t.Fatalf("save sapper state: %v", err)
	}

	dto := buildDTO(nil, scope)
	if !dto.HasSidecar {
		t.Fatal("HasSidecar = false, want true for saved sidecar")
	}
	if dto.TraceTotal != traceTailLimit+5 {
		t.Errorf("TraceTotal = %d, want %d", dto.TraceTotal, traceTailLimit+5)
	}
	if !dto.TraceTruncated {
		t.Error("TraceTruncated = false, want true when trace exceeds tail window")
	}
	if len(dto.Trace) != traceTailLimit {
		t.Fatalf("len(Trace) = %d, want %d", len(dto.Trace), traceTailLimit)
	}
	if dto.Trace[0].Detail != "event-05" || dto.Trace[len(dto.Trace)-1].Detail != "event-64" {
		t.Errorf("trace window = [%s .. %s], want tail [event-05 .. event-64]",
			dto.Trace[0].Detail, dto.Trace[len(dto.Trace)-1].Detail)
	}

	// A scope with no sidecar file must be marked so the UI does not present
	// NewState's default 80-step policy as a tracked budget.
	missing := buildDTO(nil, "sapper-missing-scope")
	if missing.HasSidecar {
		t.Error("HasSidecar = true for scope without sidecar file")
	}
	if missing.TraceTotal != 0 || missing.TraceTruncated {
		t.Errorf("missing sidecar trace_total=%d truncated=%v, want 0/false",
			missing.TraceTotal, missing.TraceTruncated)
	}
}

func TestBuildDTOKeepsShortTraceUntruncated(t *testing.T) {
	oldRoot := sapper.DefaultRoot
	t.Cleanup(func() { sapper.DefaultRoot = oldRoot })
	sapper.DefaultRoot = t.TempDir()

	scope := "sapper-short-scope"
	store, _ := sapper.Open("", scope)
	st, _ := store.LoadOrInit("")
	for i := 0; i < traceTailLimit; i++ {
		st.Trace = append(st.Trace, sapper.Trace{TS: "2026-12-04T06:00:00Z", Step: i, Event: "observe"})
	}
	if err := store.Save(st); err != nil {
		t.Fatalf("save sapper state: %v", err)
	}

	dto := buildDTO(nil, scope)
	if dto.TraceTotal != traceTailLimit || len(dto.Trace) != traceTailLimit {
		t.Errorf("trace_total=%d len=%d, want %d", dto.TraceTotal, len(dto.Trace), traceTailLimit)
	}
	if dto.TraceTruncated {
		t.Error("TraceTruncated = true for exactly tail-window trace")
	}
	if !dto.HasSidecar {
		t.Error("HasSidecar = false, want true")
	}
}
