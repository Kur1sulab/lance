import { describe, expect, it } from "vitest";

import {
  ACTION_GROUPS,
  type ActionSpec,
  actionGroupCounts,
  canonicalActionCount,
  coverageNumbers,
  isActionGroup,
  uncoveredSet,
} from "./action-space";

const SAMPLE: ActionSpec[] = [
  { kind: "recon_dns", group: "recon", executor: "recon-dns", mutating: false },
  { kind: "recon_port", group: "recon", executor: "recon-port", mutating: false },
  { kind: "scan_template", group: "scan", executor: "scan-template", mutating: false },
  { kind: "verify_replay", group: "verify", executor: "litmus", mutating: false },
  { kind: "mutate_web", group: "mutate", executor: "web-mutate", mutating: true },
  { kind: "post_lateral", group: "post", executor: "post-lateral", mutating: true },
  { kind: "meta_think", group: "meta", executor: "meta", mutating: false },
  { kind: "replay", group: "verify", executor: "litmus", mutating: false, alias_of: "verify_replay" },
];

describe("action space view model", () => {
  it("groups whatever the backend returns, without a local kind catalog", () => {
    expect(actionGroupCounts(SAMPLE)).toEqual([
      { group: "recon", count: 2, mutating: 0 },
      { group: "scan", count: 1, mutating: 0 },
      { group: "verify", count: 2, mutating: 0 },
      { group: "mutate", count: 1, mutating: 1 },
      { group: "post", count: 1, mutating: 1 },
      { group: "meta", count: 1, mutating: 0 },
    ]);
  });

  it("counts compatibility aliases separately from canonical actions", () => {
    expect(canonicalActionCount(SAMPLE)).toBe(7);
    expect(SAMPLE.length - canonicalActionCount(SAMPLE)).toBe(1);
  });

  it("keeps group names closed and rejects unknown groups", () => {
    expect(ACTION_GROUPS).toEqual(["recon", "scan", "verify", "mutate", "post", "meta"]);
    expect(isActionGroup("recon")).toBe(true);
    expect(isActionGroup("exploit")).toBe(false);
  });

  it("trusts the backend coverage numbers instead of recomputing them", () => {
    const coverage = { have: 9, total: 23, uncovered: ["recon_dns", "scan_fuzz"] };
    expect(coverageNumbers(coverage)).toEqual({ have: 9, total: 23 });
    expect([...uncoveredSet(coverage)]).toEqual(["recon_dns", "scan_fuzz"]);
    // 覆盖率不是前端从 actions 推的：给的数原样返回，哪怕和列表长度对不上。
    expect(coverageNumbers({ have: 3, total: 7, uncovered: [] })).toEqual({ have: 3, total: 7 });
  });

  it("shows nothing rather than a fake 0/0 when the API omits coverage", () => {
    expect(coverageNumbers(undefined)).toBeNull();
    expect(coverageNumbers({ have: 0, total: 0, uncovered: [] })).toBeNull();
    expect(uncoveredSet(undefined).size).toBe(0);
  });
});
