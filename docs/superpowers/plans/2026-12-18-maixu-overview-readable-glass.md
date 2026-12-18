# Maixu Overview and Readable Glass Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Implement the Maixu/脉序 operations-overview home screen and normalize the other four product UIs so Apple Glass remains present without sacrificing readability, information density, or calm desktop usability.

**Architecture:** Maixu gets a thin overview orchestration layer that consumes existing task/state/activity/timeline APIs and links back to the existing task page/detail drawer. Jianwei, Kara, AT Field, and Ukiyo receive visual readability passes only: stronger surface legibility, calmer hierarchy, reduced decorative emphasis, and preserved existing behavior/contracts. Each product remains independently testable in its own repository.

**Tech Stack:** Next.js/React/TypeScript/Tailwind/Vitest/i18n for Maixu; existing Go-embedded HTML/CSS/JS and Node/Go tests for Jianwei and AT Field; Go static report renderer for Kara; Python/HTML/CSS/JS offline replay UI for Ukiyo.

**Spec:** `docs/maixu-operations-overview-design-2026-12-18.md` plus this plan.

## Global Constraints

- Do not change API schemas, task execution, authentication, provider configuration, or existing route compatibility.
- Do not modify CHANGELOG files, rebuild or replace `server/webui/dist`, add third-party dependencies, or alter i18n key semantics.
- Do not commit, push, merge, or tag; preserve pre-existing dirty files in every repository.
- Keep technical compatibility identifiers: Diting `name=diting`, Lance `service=lance`, auth username `Lance`, AT Field technical package identifiers, and Ukiyo offline/decoy boundaries.
- Apple Glass is restrained: no gradients, glow fields, oversized hero art, decorative charts without data, or low-contrast text; real content must dominate the first viewport.
- All four existing products must remain readable at desktop density: body text 14–16px where applicable, explicit line-height, visible labels, strong surface/text contrast, and no important information encoded only by color.
- Every changed repository must finish with its own focused tests, type/build checks where applicable, and `git diff --check`.

## Review Focus

- Maixu empty/loading/error states: the overview must never invent counts or budget values when APIs are empty, loading, or unavailable; add explicit tests for each state.
- Maixu explicit `budget_steps=0`, no-sidecar provenance, and truncated trace: preserve the existing semantics in the overview and add assertions.
- Maixu task-detail deep links: clicking a recent task must preserve the existing `?id=` route/detail behavior; test both open and close/cleanup.
- Four product readability regressions: verify dark/light contrast, text wrapping, dense content, print/static output, and existing error states after visual changes.
- Protected boundaries: tests must assert no API/schema/technical-brand/CHANGELOG/dist changes are introduced by the UI passes.

---

### Task 1: Maixu Operations Overview

**Files:**
- Modify: `web/src/app/(main)/dashboard/page.tsx` or the current dashboard route resolved by the existing app router.
- Create or modify: focused overview components under `web/src/components/` or the existing dashboard-local component directory.
- Modify: existing Maixu style/token usage only where needed; use existing semantic tokens.
- Test: overview component tests colocated with the new component and/or existing `web/src/maixu-glass.test.ts`.
- Test: API/detail-link behavior using existing Vitest mocks/helpers.

**Interfaces:**
- Consumes: existing task list API, Sapper state/metrics/frontier/guard/activity data, `deriveIntentBudgetProvenance`, and `IntentBudgetTimeline` utilities.
- Produces: a readable “作战总览” page with status summary, current-run/provenance card, recent tasks, compact real timeline, actionable exceptions, refresh control, and links into existing task/detail/run routes.

- [ ] Step 1: Write failing tests for non-empty overview data, empty/error state, explicit budget 0, no-sidecar provenance, trace truncation, and recent-task `?id=` navigation.
- [ ] Step 2: Run the focused overview tests and verify they fail for the missing route/components or missing assertions.
- [ ] Step 3: Implement the overview with a restrained desktop layout: compact sidebar, fixed page header, 4–5 data-backed summary cards, recent tasks table/list, timeline panel, and “需要处理” strip. Reuse existing actions and do not duplicate task business logic.
- [ ] Step 4: Add light/dark token usage, readable text sizes/line-height, reduced-motion behavior, and responsive stacking without horizontal overflow.
- [ ] Step 5: Run focused overview tests and verify all states and deep links pass.
- [ ] Step 6: Run `npx vitest run`, `npx tsc --noEmit`, `npm run check:i18n`, `npm run generate:presets`, and `git diff --check`.

### Task 2: Jianwei Readable Glass Pass

**Files:**
- Modify only the current shipped frontend files under `tools/diting/engine-go/serve/web/` and `tools/diting/desktop-go/frontend/` plus their existing tests.
- Do not modify the frozen root `README.md` or root `diting` binary.

**Interfaces:**
- Consumes: existing Jianwei/Diting timeline, task list, error/empty states, theme boot, and print behavior.
- Produces: calmer dark/light surfaces with readable task/error text and preserved navigation/theme/print contracts.

- [ ] Step 1: Add/adjust tests for computed text/surface contrast, readable empty/error states, and no decorative legacy bridge.
- [ ] Step 2: Implement conservative surface/token adjustments: stronger panel opacity/solid fallback, fewer oversized dark voids, 14–16px body copy, explicit line-height, and restrained accent usage; preserve `GET /api/timeline`, theme migration, and print behavior.
- [ ] Step 3: Run Jianwei engine Go tests, web Node tests, desktop Node/Go/vet/build checks, and `git diff --check`.

### Task 3: Kara Readable Static Report Pass

**Files:**
- Modify only `tools/kara/engine-go/litmus/report/` renderer/assets/tests and related static report test fixtures required by the existing renderer.
- Preserve CLI-only architecture, report fields, manifest/ruling behavior, and frozen README/vc files.

**Interfaces:**
- Consumes: existing `RenderHTML`/`WriteReports` output, findings, coverage, ruling book, and dark/light theme toggle.
- Produces: a calm, legible static report with less theatrical chrome, stronger body text, better section rhythm, and preserved print/dossier output.

- [ ] Step 1: Add/adjust renderer tests for dense findings, coverage, ruling content, dark/light contrast, and print-friendly spacing.
- [ ] Step 2: Reduce oversized title/empty space and decorative glass emphasis while preserving KARA branding, report structure, ruling states, and evidence links.
- [ ] Step 3: Run focused report tests, full Go tests, vet, offline gate, and `git diff --check`.

### Task 4: AT Field Readable Answer-Card Pass

**Files:**
- Modify only `aegis/go/internal/webui/assets/` and related Go web UI tests where needed.
- Preserve Go-only answer-card contracts, collector health semantics, Python root isolation, and protected files.

**Interfaces:**
- Consumes: existing answer card, blindspot inquiry, evidence states, collector status, dark/light tokens, and error/zero-signal views.
- Produces: clearer evidence/status hierarchy, less dark-glass drama, more readable cards and tables, and preserved tri-state semantics.

- [ ] Step 1: Add/adjust tests for dark/light contrast on real composed surfaces, zero-signal wording, permission/timeout/missing states, and dense text wrapping.
- [ ] Step 2: Implement calmer tokens and layout: more opaque panels where text sits, visible labels, normal-sized headings, restrained accent, and explicit state text; do not alter API or answer-card schemas.
- [ ] Step 3: Run focused web UI tests, race/full Go tests, build/vet, JS syntax, and `git diff --check`.

### Task 5: Ukiyo Readable Replay Pass

**Files:**
- Modify only `tools/ukiyo/replay_ui/` CSS/HTML/JS and existing replay UI tests/audit fixtures required by the UI contract.
- Do not modify `honey_server.py`, `honey_world.py`, `honey_proto.py`, CHANGELOG, or unrelated fixtures.

**Interfaces:**
- Consumes: existing testimony replay, DuelCompare, error view, receipt/old-chain compatibility, and dark/light theme controls.
- Produces: a readable offline replay with calmer cards, clear raw-text hierarchy, less decorative theatrical framing, and preserved compare/error behavior.

- [ ] Step 1: Add/adjust Node/UI audit assertions for text sizing, long raw quotes, dark/light surfaces, error view, and keyboard/previous-next controls.
- [ ] Step 2: Implement restrained replay styling: readable prose width, normal headings, stronger panel contrast, less oversized ornaments, and preserved evidence/raw quote visibility rules.
- [ ] Step 3: Run all Python replay/compare/audit/selftests, all Node replay/capsule/compare/interaction tests, and `git diff --check`.

### Task 6: Cross-Product Screenshot and Integration Review

**Files:**
- No product code changes unless a failing gate requires a targeted correction.
- Update only the working session/audit note after verification; do not modify CHANGELOG files.

- [ ] Step 1: Start isolated local/mock fixtures for Maixu and each product’s offline/static UI.
- [ ] Step 2: Capture 1440×900 dark/light screenshots for Maixu overview and one representative readable surface from each other product.
- [ ] Step 3: Review screenshots for real content, text contrast, whitespace, truncation, and error/empty states.
- [ ] Step 4: Run the final per-repository status/diff/protected-path audit and record exact commands/results.

## Execution Order

1. Run Tasks 1–5 in parallel because they are repository-isolated.
2. Main controller independently runs each repository’s verification commands after subagents return; no proxy claim is accepted without fresh output.
3. Run Task 6 only after all five product slices pass their own gates.
