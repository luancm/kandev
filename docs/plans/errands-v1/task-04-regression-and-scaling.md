---
id: "04-regression-and-scaling"
title: "Verify upgrades, ordinary paths and bounded history"
status: pending
wave: 5
depends_on:
  - "02-recovery-and-return"
  - "03-parent-entry"
plan: "plan.md"
requirements:
  - REQ-TASKS-ERRANDS-001
  - REQ-TASKS-ERRANDS-002
  - REQ-TASKS-ERRANDS-003
  - REQ-TASKS-ERRANDS-004
  - REQ-TASKS-ERRANDS-005
  - REQ-TASKS-ERRANDS-006
  - REQ-TASKS-ERRANDS-007
acceptance_criteria:
  - AC-TASKS-ERRANDS-002.2
  - AC-TASKS-ERRANDS-003.3
  - AC-TASKS-ERRANDS-004.1
  - AC-TASKS-ERRANDS-005.3
  - AC-TASKS-ERRANDS-006.3
  - AC-TASKS-ERRANDS-007.2
  - AC-TASKS-ERRANDS-007.3
system_design:
  - ../../specs/tasks/system-design/errands.md
---

# Task 04: Verify upgrades, ordinary paths and bounded history

## Summary

Prove the integrated feature preserves ordinary task/session behavior and bounds both server and browser history work. Record actual base/head, equivalent fixture results, populated SQLite/PostgreSQL upgrades, and desktop/phone E2E evidence before delivery.

## In scope

- Add deterministic history/query instrumentation and benchmarks at 0, 1,000 and 10,000 completed errands, fixed visible parent/output pages of 50, then the maximum page of 200 and the 64 KiB byte boundary. New tests/scripts are feature evidence, not a new performance platform.
- Compare zero-errand task session queries, summary observations/rebuild inputs, tabs, boot/detail payload, prompt retry and queue behavior to the pinned upstream fixtures. Use SQLite EXPLAIN QUERY PLAN and PostgreSQL EXPLAIN ANALYZE/BUFFERS for errand pages and ordinary session/summary queries; report rows scanned as well as returned/materialized.
- Fresh/populated/replayed migration and restart coverage on both stores, required-store manifest and explicit-tag fixture alignment, deletion/tombstone cleanup and pending-stop/return retention. If existing delivery retention is modified, run its PostgreSQL binary workload rather than substituting unit tests.
- Broader tests of adjacent callers touched by foundational runtime seams; integrated desktop/phone flows, ordinary prompt retries, and actual profile qualification. Include `docs-maintainer` user documentation and observability guidance changes from prior slices.

## Out of scope

Unrelated baseline repairs, comparing non-equivalent branches, release/deploy, automatic PR publication, other executors, or claiming generic provider support from one mock transport.

## Acceptance

1. `TestErrandBoundedReads` and `BenchmarkErrandHistory` show keyset/indexed errand pages with no full-history materialization; fixed-page output/parent hydration stays within its documented row and byte caps at all history sizes. Zero-errand ordinary query count and serialized payload remain equal to equivalent pinned-main fixtures; worker tool events cause zero ordinary rebuilds. Record timing/hydration separately without inventing an unreviewed latency SLA.
2. `TestErrandUpgrade` replays fresh and populated migrations on SQLite and PostgreSQL, restarts with an unfinished worker/return and ordinary sessions, and preserves state/receipts. Unknown stop evidence still blocks destructive cleanup. Any baseline failure is reproduced on the exact comparison fixture and remains an explicit incomplete gate until resolved or dispositioned by the user.
3. The integrated production build, adjacent lifecycle suites, ordinary prompt-retry and errand desktop/phone flows pass. Each advertised profile has actual attach/output/stop qualification with provider/transport/version/platform and evidence; unqualified shapes remain unsupported. Record canonical target, actual CI merge base when available, final command results and all remaining limitations.

## Verification

Collect the baseline and candidate measurements with feature-local Go fixtures and the existing SQLite/PostgreSQL query-plan tools. Add a standalone comparison helper only if the fixtures cannot reproduce the required counts and sizes. Compare against an immutable baseline in an isolated checkout or export and preserve the operator's working tree.

```bash
(cd apps/backend && go test -trimpath -race ./internal/errands/... ./internal/agent/runtime/... ./internal/orchestrator/... ./internal/office/service ./internal/backendapp ./internal/task/service ./internal/task/repository/sqlite -count=1)
(cd apps/backend && KANDEV_ERRAND_LIVE_AGENT=codex-acp go test -trimpath -race ./internal/backendapp -run '^TestErrandHostWorktreeProvider$' -count=1 -v)
(cd apps/backend && go run -trimpath ./cmd/sqlguard ./internal)
(cd apps/backend && go test -trimpath -race ./internal/persistence/storeconformance -count=1)
(cd apps/backend && KANDEV_TEST_POSTGRES_DSN="${KANDEV_TEST_POSTGRES_DSN:?set an isolated PostgreSQL test DSN}" go test -trimpath -race ./internal/errands/... ./internal/persistence/storeconformance -count=1)
(cd apps/backend && go test -trimpath ./internal/backendapp -run '^TestErrandBoundedReads$' -bench '^BenchmarkErrandHistory$' -benchtime=3x -count=1)
(cd apps/web && pnpm e2e:run --project chromium tests/chat/errands.spec.ts tests/session/transient-retry.spec.ts tests/session/resilient-output-delivery.spec.ts)
(cd apps/web && pnpm e2e:run --no-build --project mobile-chrome tests/chat/mobile-errands.spec.ts tests/session/mobile-transient-retry.spec.ts tests/session/mobile-resilient-output-delivery.spec.ts)
python3 scripts/list-docs.py validate
python3 scripts/lint-spec-files.py --all
git diff --check
```

Before invoking the commands, fetch canonical `upstream/main`, pin the immutable comparison SHA and record the exact fixture commands and both SHAs in Results. Repeat the [01 Linux qualification](task-01-host-worktree.md#linux-qualification) on the integrated head with the same host capabilities and concrete profile. Record the scoped stop receipt, ongoing parent/sibling writes and the profile's admission result on a fixture without protected worker placement. The existing `transient-retry` and `resilient-output-delivery` specs cover ordinary prompt/recovery regressions. Extend them for distinct failures exposed by the shared owner changes.

`pnpm e2e:run` builds the integrated production/backend/mock assets once; the phone run reuses them only while source is unchanged. Run `pnpm install --frozen-lockfile` from `apps/` first if dependencies are absent. If retention changes, locate and run `agent_delivery_retention_postgres_binary_harness_test.go`'s exact workload prerequisites and command with the disposable PostgreSQL DSN, and record results. Release upgrade scripts under `scripts/upgrade/` are GitHub Actions/main-only; local conformance tests provide the required task evidence without faking those guards.

## Measurement receipt

Record one compact row per fixture size and page limit: baseline/head SHA, store/platform, completed errands, visible page limit, SQL rows scanned/materialized, response bytes, browser hydrated records/bytes, hydration duration, server duration, and query plan. Assert no extra ordinary session queries/records from errands, no unbounded history scans, maximum output/list body 64 KiB, and no more than requested page records (one lookahead row allowed). Report index traversal separately from materialization. Timing is diagnostic; contract bounds are deterministic counts/bytes and equivalent zero-errand behavior.

## Files likely touched

- New `apps/backend/internal/backendapp/errands_scaling_test.go` and `apps/backend/internal/errands/repository/sqlite/upgrade_test.go`.
- Required-store/explicit-tag upgrade fixtures and manifest; `internal/task/repository/sqlite/` query-plan regression tests only where needed to prove unchanged ordinary behavior.
- Existing ordinary prompt retry/queue E2E and Task 03 errand E2E files; feature-specific measurement helpers.
- `docs/public/`, `docs/agent-observability.md`, paired specifications and this plan's actual results/statuses.

## Dependencies and inputs

Task 03 and the original Task 01 public-seam receipts. Read Bounded reads, Persistence and recovery, the lifecycle evidence checklist, backend persistence guidance and exact PostgreSQL harness prerequisites. Keep direct Go invocations on consistent `-trimpath` flags; race is for completed-slice correctness, not the timing benchmark.

## Risks

Bounded browser loading can conceal a full server history read. A shared result renderer can conceal extra ordinary session rebuilds. A PostgreSQL test that skips without its DSN is not upgrade evidence; missing credentials or unavailable real-provider qualification leaves the corresponding delivery gate pending.

## Parallelism

`sequential`

## Results

Pending. Add measured fixture rows and command results here, preserving enough context to reproduce them. When every work order and paired AC passes, promote the requirement to active, design to current and plan to implemented in one reconciliation; do not do so while feasibility, provider support, migration or benchmark evidence is missing.
