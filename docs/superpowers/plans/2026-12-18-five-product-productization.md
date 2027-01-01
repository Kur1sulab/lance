# Five Product Productization Reliability Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Harden five independent products at their most failure-prone boundaries: API deadlines, polling backoff, atomic case sealing, persistence-health visibility, and atomic replay output.

**Architecture:** Each product receives one isolated vertical slice with a failing behavior test, minimal implementation, and product-specific end-to-end smoke. No cross-product integration is added. Existing schemas, routes, compatibility identifiers, and protected files remain unchanged.

**Tech Stack:** TypeScript/Next.js/Vitest, browser JavaScript/Node tests, Go, Python standard library, existing fixtures.

**Spec:** `/Users/xu./products-design/2026-12-18-five-product-productization-design.md`

## Global Constraints

- Do not add third-party dependencies, alter external API schemas, or change old CLI parameters/file compatibility.
- Do not modify CHANGELOG, dist, other product repositories; do not commit, push, merge, or tag.
- Freeze existing dirty Diting root `README.md`/`diting` and Kara root `README.md`/`vc/__init__.py`.
- Strict TDD: each slice writes a failing behavioral test before production code.
- Every slice includes a reverse case: preserve old valid state, restore after recovery, expose persistence failure, or reject alias output.
- Implementers do not start resident services and do not commit; use foreground fixtures/CLI smoke only.

## Review Focus

- Deadline must not abort a caller-provided signal incorrectly, leak timers, or turn ordinary HTTP errors into timeout errors.
- Polling backoff must not create overlapping requests, must reset after one success, and must stop while an in-flight request resolves.
- Atomic sealing must never publish a partial directory or destroy the last valid package on interruption/failure.
- Persistence error visibility must distinguish collector failure from snapshot-write failure and clear only after a real successful write.
- Atomic replay output must preserve the previous valid file when replacement fails and reject symlink/hardlink/alias targets before writing.

---

### Task 1: Maixu HTTP Deadline

**Files:**
- Modify: `/Users/xu./tools/platforms/lance/web/src/lib/api.ts`
- Test: `/Users/xu./tools/platforms/lance/web/src/lib/api.test.ts` or the existing API test file selected by the repository
- Test: overview component test only if existing error rendering needs an assertion

**Interfaces:**
- `http<T>(path: string, init?: RequestInit): Promise<T>` remains the public internal helper.
- Add an internal default timeout of 15 seconds; allow an internal `timeoutMs` option without changing wire payloads.
- On timeout throw `ApiError` with status `0` and message containing `请求超时`; preserve caller `AbortSignal` reason for caller cancellation.

- [ ] Write a failing test where a never-resolving fetch rejects only after the 15s timer is simulated, and assert timeout error/status.
- [ ] Run the focused API test and observe the expected missing timeout behavior.
- [ ] Implement timer-backed `AbortController` composition; clear timer on every resolution/rejection and do not overwrite a caller signal.
- [ ] Add tests for caller abort, ordinary 500 `ApiError`, successful JSON, and 204.
- [ ] Run focused tests, then web Vitest, tsc, i18n, preset generator, root Go/orchestrator tests, and `git diff --check`.
- [ ] Run a dashboard fixture smoke showing a stalled request produces an error state rather than indefinite loading.

### Task 2: Jianwei Polling Backoff

**Files:**
- Modify: `/Users/xu./tools/diting/desktop-go/frontend/js/api.js`
- Test: `/Users/xu./tools/diting/desktop-go/frontend/*poll*.test.js` or an existing API/tasks test file
- Test: `/Users/xu./tools/diting/engine-go/serve/web/*` only if shared contract requires it

**Interfaces:**
- Preserve `API.poll(fn, ms)` and returned `{ stop() }` API.
- Success schedules the configured `ms`; consecutive rejection schedules `min(ms * 2^errors, 10_000)`; next success resets errors to zero.
- Only one invocation may be in flight; `stop()` prevents future scheduling and does not throw if called twice.

- [ ] Write failing fake-timer tests for fixed success interval, 3 consecutive failures reaching 6400ms/10000ms cap, success reset, and stop during in-flight work.
- [ ] Run focused Node tests and observe fixed-interval behavior failing the backoff assertions.
- [ ] Implement the scheduling state machine without overlapping calls; preserve current offline status updates.
- [ ] Add the inverse test that a success after failures returns to the original interval.
- [ ] Run Node frontend tests, engine/desktop Go tests/vet/native+Windows build, and `git diff --check`.
- [ ] Run a local frontend fixture with `/api/scans` failing then recovering; record visible offline/error state and request schedule.

### Task 3: Kara Atomic Case Seal

**Files:**
- Modify: `/Users/xu./tools/kara/engine-go/bench/store.go`
- Test: `/Users/xu./tools/kara/engine-go/bench/store_test.go` or a new atomic sealing test file
- Preserve: existing `integrity.go`, bench-v3/legacy semantics, and protected root files

**Interfaces:**
- Preserve `WriteCase(dir string, pkg *Package, dossier string) error`, `LoadCase`, `ExportDossier` signatures.
- Build a staging directory adjacent to the target, write all raw/evidence/report/manifest files there, fsync files where supported, then publish with a rename strategy that preserves the previous valid target until the new tree is complete.
- No partial staging directory may be mistaken for a valid case; cleanup is best-effort and must not remove a pre-existing valid target.

- [ ] Write failing tests that inject a write failure before manifest publication and assert the old `LoadCase` remains valid and no partial target is accepted.
- [ ] Run focused tests to observe direct-write behavior failing the preservation assertion.
- [ ] Implement staging and atomic publication using only the standard library and existing directory layout.
- [ ] Add success test asserting immediate `LoadCase` passes, all three digests match, and legacy bench-v1/v2 behavior remains.
- [ ] Run bench/ruling/integrity/CLI tests, full Go/vet, offline checks, and `git diff --check`.
- [ ] Run the real CLI `bench --inbox ... --case ... --format json` against a local fixture, then reload the written case with the CLI.

### Task 4: AT Field Persistence Health

**Files:**
- Modify: `/Users/xu./aegis/go/internal/store/bridge.go` and the smallest existing health DTO/handler path needed
- Test: existing `go/internal/store/collectors_test.go`, service/API/webui tests as appropriate
- Preserve: collector semantics, answer-card schema compatibility, Python root, protected files

**Interfaces:**
- Extend internal/store metadata with read-only snapshot persistence status: last attempt time, last success time, and sanitized last error; do not change collector `LastError` meaning.
- `/health` and answer-card diagnostic projection may expose status under an additive field only if the existing DTO convention supports it; otherwise expose the same information in existing diagnostic text without schema break.
- A successful subsequent write clears the persistence error; collector availability remains based on collector health, not disk-write status.

- [ ] Write failing tests using a controlled unwritable/failed writer seam and assert the persistence error is observable while collector availability stays unchanged.
- [ ] Run focused store/API tests and observe missing visibility.
- [ ] Implement the smallest injectable write-status seam and sanitized diagnostic projection; preserve atomic file semantics.
- [ ] Add recovery test: failure then successful flush clears the error and updates success timestamp.
- [ ] Run focused race tests, full Go tests, build/vet, JS syntax, and `git diff --check`.
- [ ] Run a real scratch `atfieldd --serve`/answer smoke with fixture data and read back health/answer diagnostics.

### Task 5: Ukiyo Atomic Replay Output

**Files:**
- Modify: `/Users/xu./tools/ukiyo/ukiyo_capsule.py`
- Test: `test_ukiyo_capsule.py` and/or a new focused atomic-output test
- Preserve: `ukiyo.py` alias checks, receipt schema, replay UI contracts, honey/decoy files

**Interfaces:**
- Preserve `write_scroll(output, chain, *, mode, compare_error)` and `cmd_replay` behavior/exit codes.
- Write to a same-directory temporary file, flush and `os.fsync`, then atomically replace only after the temp file is complete; never follow a symlink/hardlink target or replace an input alias.
- If replacement fails, retain the existing valid destination and report a readable stderr error.

- [ ] Write failing tests for interrupted/failed replacement preserving an old valid output, successful output completeness, and symlink/hardlink/alias rejection.
- [ ] Run focused Python tests and observe direct write behavior failing the preservation test.
- [ ] Implement atomic same-directory writing with standard-library primitives and cleanup of only the owned temporary file.
- [ ] Add a positive test reading the output as complete HTML and checking the embedded capsule payload.
- [ ] Run all Ukiyo Python/Node/audit/selftests and `git diff --check`.
- [ ] Run `python3 ukiyo.py replay --chain fixtures/receipt_testimony_chain.json --output <scratch>` and parse the resulting HTML/serve it locally for a smoke check.

## Integration Order

1. Dispatch Tasks 1–5 in parallel: each repository and file ownership is independent.
2. Main controller independently re-runs every repository gate and the real smoke after all child work returns.
3. Do not commit or push in this wave; prepare a productization audit/session record only after verification.
