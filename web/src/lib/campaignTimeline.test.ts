import { readFileSync } from "node:fs";
import { resolve } from "node:path";

import { describe, expect, it } from "vitest";

import {
  CAMPAIGN_TIMELINE_KINDS,
  type CampaignSnapshot,
  type CampaignTimelineEntry,
  buildCampaignTimeline,
} from "./campaignTimeline";

function fullSnapshot(): CampaignSnapshot {
  return {
    state: {
      id: "camp-7",
      status: "running",
      label: "战役 7",
      updated_at: "2026-12-18T08:00:00Z",
      evidence_id: "state:run-7",
    },
    events: [
      { id: "e2", ts: "2026-12-18T08:20:00Z", type: "verify", status: "passed", detail: "复验通过" },
      { id: "e1", ts: "2026-12-18T08:10:00Z", type: "admit", status: "admitted", detail: "准入一条意图" },
    ],
    gates: [
      {
        id: "g1",
        name: "scope gate",
        ts: "2026-12-18T08:15:00Z",
        pass: true,
        status: "passed",
        evidence: ["ev-1"],
      },
    ],
    evidence: [
      {
        id: "ev-1",
        ts: "2026-12-18T08:16:00Z",
        title: "HTTP 200 回显",
        status: "verified",
        verified: true,
        provenance: ["capture:req-42"],
      },
    ],
    budget: { budget_steps: 12, spent: 4, ts: "2026-12-18T08:30:00Z" },
  };
}

function statusOf(entries: CampaignTimelineEntry[], id: string): string {
  const entry = entries.find((item) => item.id === id);
  if (!entry) throw new Error(`missing entry ${id}`);
  return entry.status;
}

describe("buildCampaignTimeline", () => {
  it("returns an empty timeline for an empty snapshot", () => {
    expect(buildCampaignTimeline({})).toEqual([]);
    expect(
      buildCampaignTimeline({ state: null, events: [], gates: [], evidence: [], budget: null }),
    ).toEqual([]);
  });

  it("projects state, events, gates, evidence and budget from real snapshot fields", () => {
    const entries = buildCampaignTimeline(fullSnapshot());

    expect(entries.map((entry) => [entry.kind, entry.id])).toEqual([
      ["state", "state:camp-7"],
      ["event", "event:e1"],
      ["gate", "gate:g1"],
      ["evidence", "evidence:ev-1"],
      ["event", "event:e2"],
      ["budget", "budget:current"],
    ]);
    expect(entries.map((entry) => entry.ts)).toEqual([
      "2026-12-18T08:00:00Z",
      "2026-12-18T08:10:00Z",
      "2026-12-18T08:15:00Z",
      "2026-12-18T08:16:00Z",
      "2026-12-18T08:20:00Z",
      "2026-12-18T08:30:00Z",
    ]);

    const state = entries[0];
    expect(state.label).toBe("战役 7");
    expect(state.status).toBe("running");
    expect(state.evidence_ref).toBe("state:run-7");
    expect(state.provenance_ids).toEqual(["state:run-7", "camp-7"]);

    const gate = entries.find((entry) => entry.id === "gate:g1");
    expect(gate?.label).toBe("scope gate");
    expect(gate?.status).toBe("passed");
    expect(gate?.evidence_ref).toBe("ev-1");
    expect(gate?.provenance_ids).toEqual(["ev-1", "g1"]);

    const evidence = entries.find((entry) => entry.id === "evidence:ev-1");
    expect(evidence?.label).toBe("HTTP 200 回显");
    expect(evidence?.status).toBe("verified");
    expect(evidence?.evidence_ref).toBe("capture:req-42");
    expect(evidence?.provenance_ids).toEqual(["capture:req-42", "ev-1"]);

    const budget = entries.find((entry) => entry.kind === "budget");
    expect(budget?.label).toBe("8/12");
    expect(budget?.status).toBe("remaining");
    expect(budget?.budget_steps).toBe(12);
    expect(budget?.budget_left).toBe(8);
    expect(budget?.evidence_ref).toBe("unknown");
    expect(budget?.provenance_ids).toEqual([]);

    for (const entry of entries) {
      expect(CAMPAIGN_TIMELINE_KINDS).toContain(entry.kind);
      expect(entry.budget_steps).toBe(12);
      expect(entry.budget_left).toBe(8);
      expect(entry.label.length).toBeGreaterThan(0);
      expect(entry.status.length).toBeGreaterThan(0);
      if (entry.kind !== "budget") expect(entry.provenance_ids.length).toBeGreaterThan(0);
    }
  });

  it("preserves an explicit budget_steps=0 and never falls back to a default budget", () => {
    const snapshot = fullSnapshot();
    snapshot.budget = {
      budget_steps: 0,
      spent: 7,
      budget_total: 80,
      budget_left: 73,
      ts: "2026-12-18T08:30:00Z",
    };

    const entries = buildCampaignTimeline(snapshot);
    const budget = entries.find((entry) => entry.kind === "budget");

    expect(budget?.budget_steps).toBe(0);
    expect(budget?.budget_left).toBe(0);
    expect(budget?.status).toBe("unbounded");
    expect(budget?.label).toBe("0/0");
    expect(entries.every((entry) => entry.budget_steps === 0)).toBe(true);
    expect(entries.every((entry) => entry.budget_left === 0)).toBe(true);
    expect(entries.some((entry) => entry.budget_steps === 80)).toBe(false);
  });

  it("never promotes blocked or uncertain gates/evidence to verified", () => {
    const snapshot: CampaignSnapshot = {
      gates: [
        { id: "g-blocked", status: "blocked", pass: true, ts: "2026-12-18T09:00:00Z" },
        { id: "g-uncertain", status: "uncertain", pass: true, ts: "2026-12-18T09:01:00Z" },
        { id: "g-flag-blocked", status: "verified", blocked: true, ts: "2026-12-18T09:02:00Z" },
        { id: "g-flag-uncertain", uncertain: true, pass: true, ts: "2026-12-18T09:03:00Z" },
        { id: "g-contradiction", status: "verified", pass: false, ts: "2026-12-18T09:04:00Z" },
        { id: "g-str-blocked", blocked: "true" as unknown as boolean, pass: true, ts: "2026-12-18T09:04:30Z" },
        { id: "g-pass", pass: true, ts: "2026-12-18T09:05:00Z" },
        { id: "g-fail", pass: false, ts: "2026-12-18T09:06:00Z" },
      ],
      evidence: [
        { id: "ev-blocked", status: "blocked", verified: true, ts: "2026-12-18T09:07:00Z" },
        { id: "ev-uncertain", status: "uncertain", verified: true, ts: "2026-12-18T09:08:00Z" },
        { id: "ev-flag-uncertain", uncertain: true, verified: true, ts: "2026-12-18T09:09:00Z" },
        { id: "ev-flag-blocked", blocked: true, verified: true, ts: "2026-12-18T09:10:00Z" },
        { id: "ev-str-uncertain", uncertain: "true" as unknown as boolean, verified: true, ts: "2026-12-18T09:10:30Z" },
        { id: "ev-label-vs-flag", status: "verified", verified: false, ts: "2026-12-18T09:11:00Z" },
        { id: "ev-verified", status: "verified", ts: "2026-12-18T09:12:00Z" },
        { id: "ev-verified-flag", verified: true, ts: "2026-12-18T09:13:00Z" },
      ],
    };

    const entries = buildCampaignTimeline(snapshot);

    expect(statusOf(entries, "gate:g-blocked")).toBe("blocked");
    expect(statusOf(entries, "gate:g-uncertain")).toBe("uncertain");
    expect(statusOf(entries, "gate:g-flag-blocked")).toBe("blocked");
    expect(statusOf(entries, "gate:g-flag-uncertain")).toBe("uncertain");
    expect(statusOf(entries, "gate:g-contradiction")).toBe("failed");
    expect(statusOf(entries, "gate:g-str-blocked")).toBe("blocked");
    expect(statusOf(entries, "gate:g-pass")).toBe("passed");
    expect(statusOf(entries, "gate:g-fail")).toBe("failed");

    expect(statusOf(entries, "evidence:ev-blocked")).toBe("blocked");
    expect(statusOf(entries, "evidence:ev-uncertain")).toBe("uncertain");
    expect(statusOf(entries, "evidence:ev-flag-uncertain")).toBe("uncertain");
    expect(statusOf(entries, "evidence:ev-flag-blocked")).toBe("blocked");
    expect(statusOf(entries, "evidence:ev-str-uncertain")).toBe("uncertain");
    expect(statusOf(entries, "evidence:ev-label-vs-flag")).toBe("unverified");
    expect(statusOf(entries, "evidence:ev-verified")).toBe("verified");
    expect(statusOf(entries, "evidence:ev-verified-flag")).toBe("verified");

    for (const entry of entries) {
      if (entry.id.includes("blocked")) expect(entry.status).not.toBe("verified");
      if (entry.id.includes("uncertain")) expect(entry.status).not.toBe("verified");
    }
  });

  it("retains evidence provenance ids without rewriting them", () => {
    const snapshot: CampaignSnapshot = {
      events: [
        {
          id: "e1",
          ts: "2026-12-18T10:00:00Z",
          detail: "验证请求",
          evidence_id: "EV-1",
          provenance_ids: ["trace:verify:7"],
        },
      ],
      gates: [
        {
          id: "g1",
          ts: "2026-12-18T10:01:00Z",
          name: "evidence gate",
          status: "passed",
          evidence: ["ev-1", "ev-2"],
        },
      ],
      evidence: [
        {
          id: "ev-1",
          ts: "2026-12-18T10:02:00Z",
          title: "响应回显",
          status: "uncertain",
          provenance: ["capture:req-42", "trace:verify:7"],
        },
      ],
      budget: {
        id: "b1",
        budget_steps: 3,
        spent: 1,
        ts: "2026-12-18T10:03:00Z",
        evidence_id: "policy:budget_steps",
      },
    };

    const entries = buildCampaignTimeline(snapshot);
    const event = entries.find((entry) => entry.id === "event:e1");
    const gate = entries.find((entry) => entry.id === "gate:g1");
    const evidence = entries.find((entry) => entry.id === "evidence:ev-1");
    const budget = entries.find((entry) => entry.kind === "budget");

    expect(event?.evidence_ref).toBe("EV-1");
    expect(event?.provenance_ids).toEqual(["EV-1", "trace:verify:7", "e1"]);
    expect(gate?.evidence_ref).toBe("ev-1");
    expect(gate?.provenance_ids).toEqual(["ev-1", "ev-2", "g1"]);
    expect(evidence?.evidence_ref).toBe("capture:req-42");
    expect(evidence?.provenance_ids).toEqual(["capture:req-42", "trace:verify:7", "ev-1"]);
    expect(budget?.evidence_ref).toBe("policy:budget_steps");
    expect(budget?.provenance_ids).toEqual(["policy:budget_steps", "b1"]);
  });

  it("marks missing fields as explicit unknown instead of inventing values", () => {
    const snapshot: CampaignSnapshot = {
      state: {},
      events: [{}],
      gates: [{}],
      evidence: [{}],
      budget: {},
    };

    const entries = buildCampaignTimeline(snapshot);

    expect(entries).toHaveLength(5);
    expect(entries.find((entry) => entry.kind === "state")?.id).toBe("state:current");
    expect(entries.find((entry) => entry.kind === "budget")?.id).toBe("budget:current");
    for (const entry of entries) {
      expect(entry.ts).toBe("unknown");
      expect(entry.label).toBe("unknown");
      expect(entry.status).toBe("unknown");
      expect(entry.evidence_ref).toBe("unknown");
      expect(entry.provenance_ids).toEqual([]);
      expect(entry.budget_steps).toBeNull();
      expect(entry.budget_left).toBeNull();
    }
  });

  it("sorts by timestamp then stable id independent of input order", () => {
    const events = [
      { id: "e-unknown", detail: "无时间事件" },
      { id: "e-b", ts: "2026-12-18T11:00:00Z", detail: "同刻 B" },
      { id: "e-late", ts: "2026-12-18T12:00:00Z", detail: "较晚" },
      { id: "e-a", ts: "2026-12-18T11:00:00Z", detail: "同刻 A" },
    ];
    const gates = [
      { id: "g-2", ts: "2026-12-18T11:00:00Z", name: "gate 2", status: "passed" },
      { id: "g-1", ts: "2026-12-18T11:00:00Z", name: "gate 1", status: "blocked" },
    ];
    const evidence = [
      { id: "ev-2", ts: "2026-12-18T11:00:00Z", title: "evidence 2", status: "uncertain" },
      { id: "ev-1", ts: "2026-12-18T11:00:00Z", title: "evidence 1", status: "verified" },
    ];
    const snapshot: CampaignSnapshot = {
      state: { id: "camp", status: "running", ts: "2026-12-18T10:00:00Z" },
      events,
      gates,
      evidence,
      budget: { budget_steps: 4, spent: 1, ts: "2026-12-18T13:00:00Z" },
    };

    const first = buildCampaignTimeline(snapshot);
    const second = buildCampaignTimeline(snapshot);
    const shuffled = buildCampaignTimeline({
      ...snapshot,
      events: [...events].reverse(),
      gates: [...gates].reverse(),
      evidence: [...evidence].reverse(),
    });

    expect(second).toEqual(first);
    expect(shuffled).toEqual(first);

    expect(first.map((entry) => entry.id)).toEqual([
      "state:camp",
      "event:e-a",
      "event:e-b",
      "evidence:ev-1",
      "evidence:ev-2",
      "gate:g-1",
      "gate:g-2",
      "event:e-late",
      "budget:current",
      "event:e-unknown",
    ]);
    expect(first.at(-1)?.id).toBe("event:e-unknown");
    expect(first.at(-1)?.ts).toBe("unknown");
  });

  it("clamps exhausted budgets and leaves missing spend as unknown", () => {
    const exhausted = buildCampaignTimeline({
      budget: { budget_steps: 5, spent: 9, ts: "2026-12-18T14:00:00Z" },
    }).find((entry) => entry.kind === "budget");
    expect(exhausted?.budget_steps).toBe(5);
    expect(exhausted?.budget_left).toBe(0);
    expect(exhausted?.status).toBe("exhausted");

    const unknownSpend = buildCampaignTimeline({
      budget: { budget_steps: 5, ts: "2026-12-18T14:00:00Z" },
    }).find((entry) => entry.kind === "budget");
    expect(unknownSpend?.budget_steps).toBe(5);
    expect(unknownSpend?.budget_left).toBeNull();
    expect(unknownSpend?.status).toBe("unknown");
    expect(unknownSpend?.label).toBe("unknown");

    const noBudget = buildCampaignTimeline({
      events: [{ id: "e1", ts: "2026-12-18T14:00:00Z", detail: "没有预算字段" }],
    });
    expect(noBudget.some((entry) => entry.kind === "budget")).toBe(false);
    expect(noBudget.every((entry) => entry.budget_steps === null && entry.budget_left === null)).toBe(true);

    // budget_total alias is only used when budget_steps is absent; an invalid
    // budget_steps value stays unknown instead of borrowing another field.
    const alias = buildCampaignTimeline({
      budget: { budget_total: 10, spent: 4, ts: "2026-12-18T14:00:00Z" },
    }).find((entry) => entry.kind === "budget");
    expect(alias?.budget_steps).toBe(10);
    expect(alias?.budget_left).toBe(6);
    expect(alias?.status).toBe("remaining");
    expect(alias?.evidence_ref).toBe("unknown");

    const invalidSteps = buildCampaignTimeline({
      budget: { budget_steps: "not-a-number" as unknown as number, budget_total: 80, ts: "2026-12-18T14:00:00Z" },
    }).find((entry) => entry.kind === "budget");
    expect(invalidSteps?.budget_steps).toBeNull();
    expect(invalidSteps?.budget_left).toBeNull();
    expect(invalidSteps?.status).toBe("unknown");
  });

  it("stays a pure deterministic module (no clock, randomness, network or default budget)", () => {
    const source = readFileSync(resolve(process.cwd(), "src/lib/campaignTimeline.ts"), "utf8");

    expect(source).not.toContain("Date.now");
    expect(source).not.toContain("Math.random");
    expect(source).not.toContain("fetch(");
    expect(source).not.toContain("setTimeout");
    expect(source).not.toContain("budget_steps: 80");
  });
});
describe("buildCampaignTimeline review regressions", () => {
  it("scans every status alias for blocked/uncertain with blocked taking precedence", () => {
    const snapshot: CampaignSnapshot = {
      state: { id: "s1", status: "running", phase: "blocked", ts: "2026-12-19T01:00:00Z" },
      events: [
        { id: "e-outcome", status: "ok", outcome: "uncertain", ts: "2026-12-19T01:01:00Z" },
        { id: "e-result", status: "ok", result: "blocked", ts: "2026-12-19T01:02:00Z" },
        { id: "e-phase", status: "ok", phase: "uncertain", ts: "2026-12-19T01:03:00Z" },
        { id: "e-both", status: "uncertain", outcome: "blocked", ts: "2026-12-19T01:04:00Z" },
        { id: "e-flag-vs-alias", status: "uncertain", blocked: " TRUE ", ts: "2026-12-19T01:05:00Z" },
      ],
      gates: [
        { id: "g-verdict", status: "passed", verdict: "blocked", ts: "2026-12-19T01:06:00Z" },
        { id: "g-result-upper", status: "passed", result: "UNCERTAIN", ts: "2026-12-19T01:07:00Z" },
      ],
      evidence: [
        { id: "ev-verdict", status: "verified", verdict: "blocked", ts: "2026-12-19T01:08:00Z" },
        { id: "ev-verification", status: "verified", verification: "uncertain", ts: "2026-12-19T01:09:00Z" },
        { id: "ev-state", status: "verified", state: "blocked", ts: "2026-12-19T01:10:00Z" },
      ],
    };

    const entries = buildCampaignTimeline(snapshot);

    expect(statusOf(entries, "state:s1")).toBe("blocked");
    expect(statusOf(entries, "event:e-outcome")).toBe("uncertain");
    expect(statusOf(entries, "event:e-result")).toBe("blocked");
    expect(statusOf(entries, "event:e-phase")).toBe("uncertain");
    expect(statusOf(entries, "event:e-both")).toBe("blocked");
    expect(statusOf(entries, "event:e-flag-vs-alias")).toBe("blocked");
    expect(statusOf(entries, "gate:g-verdict")).toBe("blocked");
    expect(statusOf(entries, "gate:g-result-upper")).toBe("uncertain");
    expect(statusOf(entries, "evidence:ev-verdict")).toBe("blocked");
    expect(statusOf(entries, "evidence:ev-verification")).toBe("uncertain");
    expect(statusOf(entries, "evidence:ev-state")).toBe("blocked");
  });

  it("recognizes blocked/uncertain flags regardless of case or surrounding whitespace", () => {
    const snapshot: CampaignSnapshot = {
      events: [
        { id: "e-upper", status: "ok", detail: "upper", blocked: "TRUE", ts: "2026-12-19T02:00:00Z" },
        { id: "e-mixed", status: "ok", detail: "mixed", uncertain: " True ", ts: "2026-12-19T02:01:00Z" },
        { id: "e-pad", status: "ok", detail: "pad", blocked: " 1 ", ts: "2026-12-19T02:02:00Z" },
        { id: "e-false", status: "ok", detail: "false", blocked: "FALSE", ts: "2026-12-19T02:03:00Z" },
        { id: "e-zero", status: "ok", detail: "zero", uncertain: " 0 ", ts: "2026-12-19T02:04:00Z" },
        { id: "e-blank", status: "ok", detail: "blank", blocked: "   ", ts: "2026-12-19T02:05:00Z" },
      ],
    };

    const entries = buildCampaignTimeline(snapshot);

    expect(statusOf(entries, "event:e-upper")).toBe("blocked");
    expect(statusOf(entries, "event:e-mixed")).toBe("uncertain");
    expect(statusOf(entries, "event:e-pad")).toBe("blocked");
    expect(statusOf(entries, "event:e-false")).toBe("ok");
    expect(statusOf(entries, "event:e-zero")).toBe("ok");
    expect(statusOf(entries, "event:e-blank")).toBe("ok");
  });

  it("treats negative budget totals and negative spend as unknown instead of clamping", () => {
    const budgetOf = (budget: CampaignSnapshot["budget"]) =>
      buildCampaignTimeline({ budget }).find((entry) => entry.kind === "budget");

    const negativeSteps = budgetOf({ budget_steps: -5, spent: 1, ts: "2026-12-19T03:00:00Z" });
    expect(negativeSteps?.budget_steps).toBeNull();
    expect(negativeSteps?.budget_left).toBeNull();
    expect(negativeSteps?.status).toBe("unknown");
    expect(negativeSteps?.label).toBe("unknown");

    const negativeTotal = budgetOf({ budget_total: -3, spent: 1, ts: "2026-12-19T03:01:00Z" });
    expect(negativeTotal?.budget_steps).toBeNull();
    expect(negativeTotal?.budget_left).toBeNull();
    expect(negativeTotal?.status).toBe("unknown");

    const negativeStepsWithTotal = budgetOf({
      budget_steps: -5,
      budget_total: 80,
      spent: 1,
      ts: "2026-12-19T03:02:00Z",
    });
    expect(negativeStepsWithTotal?.budget_steps).toBeNull();
    expect(negativeStepsWithTotal?.budget_left).toBeNull();
    expect(negativeStepsWithTotal?.status).toBe("unknown");

    const stringNegative = budgetOf({
      budget_steps: "-7" as unknown as number,
      spent: 1,
      ts: "2026-12-19T03:03:00Z",
    });
    expect(stringNegative?.budget_steps).toBeNull();
    expect(stringNegative?.status).toBe("unknown");

    const negativeSpent = budgetOf({ budget_steps: 10, spent: -2, ts: "2026-12-19T03:04:00Z" });
    expect(negativeSpent?.budget_steps).toBe(10);
    expect(negativeSpent?.budget_left).toBeNull();
    expect(negativeSpent?.status).toBe("unknown");
    expect(negativeSpent?.label).toBe("unknown");

    const negativeBudgetSpent = budgetOf({ budget_steps: 10, budget_spent: -4, ts: "2026-12-19T03:05:00Z" });
    expect(negativeBudgetSpent?.budget_steps).toBe(10);
    expect(negativeBudgetSpent?.budget_left).toBeNull();
    expect(negativeBudgetSpent?.status).toBe("unknown");
  });

  it("sorts timezone-less timestamps as UTC regardless of the host timezone", () => {
    const snapshot: CampaignSnapshot = {
      events: [
        { id: "e-naive", ts: "2026-12-19 11:00:00", detail: "naive", status: "ok" },
        { id: "e-utc", ts: "2026-12-19T10:30:00Z", detail: "utc", status: "ok" },
        { id: "e-offset", ts: "2026-12-19T19:00:00+08:00", detail: "offset", status: "ok" },
        { id: "e-naive-t", ts: "2026-12-19T11:00:00", detail: "naive T", status: "ok" },
        { id: "e-late", ts: "2026-12-19T12:00:00Z", detail: "late", status: "ok" },
        { id: "e-bogus", ts: "not-a-timestamp", detail: "bogus", status: "ok" },
      ],
    };

    const originalTz = process.env.TZ;
    try {
      process.env.TZ = "UTC";
      const utcOrder = buildCampaignTimeline(snapshot).map((entry) => entry.id);
      process.env.TZ = "America/New_York";
      const newYorkOrder = buildCampaignTimeline(snapshot).map((entry) => entry.id);
      process.env.TZ = "Asia/Shanghai";
      const shanghaiOrder = buildCampaignTimeline(snapshot).map((entry) => entry.id);

      expect(newYorkOrder).toEqual(utcOrder);
      expect(shanghaiOrder).toEqual(utcOrder);
      expect(utcOrder).toEqual([
        "event:e-utc",
        "event:e-naive",
        "event:e-naive-t",
        "event:e-offset",
        "event:e-late",
        "event:e-bogus",
      ]);
    } finally {
      process.env.TZ = originalTz;
    }
  });

  it("breaks same-id same-instant ties by the raw timestamp so input order never matters", () => {
    const plain = { id: "e-dup", ts: "2026-12-19T11:00:00Z", detail: "重复事件", status: "ok" };
    const millis = { id: "e-dup", ts: "2026-12-19T11:00:00.000Z", detail: "重复事件", status: "ok" };

    const forward = buildCampaignTimeline({ events: [plain, millis] });
    const backward = buildCampaignTimeline({ events: [millis, plain] });

    expect(backward).toEqual(forward);
    expect(forward.map((entry) => entry.ts)).toEqual([
      "2026-12-19T11:00:00.000Z",
      "2026-12-19T11:00:00Z",
    ]);

    const offset = { id: "e-dup", ts: "2026-12-19T19:00:00+08:00", detail: "重复事件", status: "ok" };
    const offsetForward = buildCampaignTimeline({ events: [plain, offset] });
    const offsetBackward = buildCampaignTimeline({ events: [offset, plain] });
    expect(offsetBackward).toEqual(offsetForward);
    // Raw string order breaks the tie: "11:..." sorts before "19:...".
    expect(offsetForward.map((entry) => entry.ts)).toEqual([
      "2026-12-19T11:00:00Z",
      "2026-12-19T19:00:00+08:00",
    ]);
  });

  it("never falls back to the record's own id as evidence_ref", () => {
    const entries = buildCampaignTimeline({
      state: { id: "s-own", status: "running", ts: "2026-12-19T04:00:00Z" },
      events: [{ id: "e-own", status: "ok", detail: "无引用", ts: "2026-12-19T04:01:00Z" }],
      gates: [{ id: "g-own", name: "gate", status: "passed", ts: "2026-12-19T04:02:00Z" }],
      evidence: [{ id: "ev-own", title: "证据", status: "verified", ts: "2026-12-19T04:03:00Z" }],
    });

    const byId = (id: string) => entries.find((entry) => entry.id === id);
    expect(byId("state:s-own")?.evidence_ref).toBe("unknown");
    expect(byId("event:e-own")?.evidence_ref).toBe("unknown");
    expect(byId("gate:g-own")?.evidence_ref).toBe("unknown");
    expect(byId("evidence:ev-own")?.evidence_ref).toBe("unknown");
    expect(byId("state:s-own")?.provenance_ids).toEqual(["s-own"]);
    expect(byId("event:e-own")?.provenance_ids).toEqual(["e-own"]);
    expect(byId("gate:g-own")?.provenance_ids).toEqual(["g-own"]);
    expect(byId("evidence:ev-own")?.provenance_ids).toEqual(["ev-own"]);
  });

  it("keeps budget evidence_ref unknown when the source carries no explicit provenance", () => {
    const budgetOf = (budget: CampaignSnapshot["budget"]) =>
      buildCampaignTimeline({ budget }).find((entry) => entry.kind === "budget");

    const bare = budgetOf({ budget_steps: 12, spent: 4, ts: "2026-12-19T05:00:00Z" });
    expect(bare?.evidence_ref).toBe("unknown");
    expect(bare?.provenance_ids).toEqual([]);

    const idOnly = budgetOf({ id: "b1", budget_steps: 12, spent: 4, ts: "2026-12-19T05:01:00Z" });
    expect(idOnly?.evidence_ref).toBe("unknown");
    expect(idOnly?.provenance_ids).toEqual(["b1"]);

    const explicit = budgetOf({
      id: "b1",
      budget_steps: 12,
      spent: 4,
      evidence: [{ ref: "budget:policy" }],
      ts: "2026-12-19T05:02:00Z",
    });
    expect(explicit?.evidence_ref).toBe("budget:policy");
    expect(explicit?.provenance_ids).toEqual(["budget:policy", "b1"]);

    expect(bare?.provenance_ids.some((ref) => ref.startsWith("budget:"))).toBe(false);
    expect(idOnly?.provenance_ids.some((ref) => ref.startsWith("budget:"))).toBe(false);
  });

  it("keeps provenance strings verbatim and accepts object and non-string provenance entries", () => {
    const entries = buildCampaignTimeline({
      events: [
        { id: "e-ws", status: "ok", detail: "空白保留", evidence_id: "  EV-WS  ", ts: "2026-12-19T06:00:00Z" },
        {
          id: "e-obj",
          status: "ok",
          detail: "对象引用",
          evidence: [{ id: "EV-obj" }, { ref: "ref-obj" }, { id: "obj-both", ref: "ref-ignored" }],
          provenance: { id: "PROV-1" },
          provenance_ids: [42, { id: "PID-Obj" }, { ref: "PID-Ref" }, null, true, "   ", "dup", "dup"] as never,
          evidence_refs: ["alias-ref"],
          refs: ["ref-list"],
          ts: "2026-12-19T06:01:00Z",
        },
      ],
    });

    const ws = entries.find((entry) => entry.id === "event:e-ws");
    expect(ws?.evidence_ref).toBe("  EV-WS  ");
    expect(ws?.provenance_ids).toEqual(["  EV-WS  ", "e-ws"]);

    const obj = entries.find((entry) => entry.id === "event:e-obj");
    expect(obj?.evidence_ref).toBe("EV-obj");
    expect(obj?.provenance_ids).toEqual([
      "EV-obj",
      "ref-obj",
      "obj-both",
      "42",
      "PID-Obj",
      "PID-Ref",
      "dup",
      "PROV-1",
      "alias-ref",
      "ref-list",
      "e-obj",
    ]);
  });
});