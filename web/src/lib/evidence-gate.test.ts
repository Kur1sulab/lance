import { describe, expect, it } from "vitest";

import { summarizeEvidenceGate } from "./evidence-gate";

describe("summarizeEvidenceGate", () => {
  it("counts verified facts and evidence references separately", () => {
    expect(
      summarizeEvidenceGate([
        { verified: true, evidence: "/evidence/one.txt" },
        { verified: false, evidence: "" },
        { verified: true, evidence: "  /evidence/two.txt  " },
      ]),
    ).toEqual({
      total: 3,
      verified: 2,
      withEvidence: 2,
      missingEvidence: 1,
      state: "partial",
    });
  });

  it("only reports a passed gate when every fact is verified and referenced", () => {
    expect(summarizeEvidenceGate([{ verified: true, evidence: "capture.txt" }])).toEqual({
      total: 1,
      verified: 1,
      withEvidence: 1,
      missingEvidence: 0,
      state: "passed",
    });
  });

  it("keeps an empty graph distinct from a failed gate", () => {
    expect(summarizeEvidenceGate([])).toEqual({
      total: 0,
      verified: 0,
      withEvidence: 0,
      missingEvidence: 0,
      state: "empty",
    });
  });
});
