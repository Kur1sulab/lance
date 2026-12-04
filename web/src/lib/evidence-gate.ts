export type EvidenceGateFact = {
  verified: boolean;
  evidence?: string;
};

export type EvidenceGateSummary = {
  total: number;
  verified: number;
  withEvidence: number;
  missingEvidence: number;
  state: "empty" | "partial" | "passed";
};

export function summarizeEvidenceGate(facts: EvidenceGateFact[]): EvidenceGateSummary {
  const total = facts.length;
  const verified = facts.filter((fact) => fact.verified).length;
  const withEvidence = facts.filter((fact) => Boolean(fact.evidence?.trim())).length;
  const missingEvidence = total - withEvidence;
  const state = total === 0 ? "empty" : verified === total && withEvidence === total ? "passed" : "partial";
  return { total, verified, withEvidence, missingEvidence, state };
}
