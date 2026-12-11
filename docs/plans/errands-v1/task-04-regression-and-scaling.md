---
id: "04-regression-and-scaling"
title: "Verify upgrades, ordinary paths and bounded history"
status: implemented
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
(cd apps/backend && KANDEV_TEST_POSTGRES_DSN="${KANDEV_TEST_POSTGRES_DSN:?set an isolated PostgreSQL test DSN}" go test -trimpath ./internal/errands -run '^TestErrand(BoundedReads|SparseOutputAdvancesWithinPageLimit|MixedOutputAdvancesWithinPageLimit|AgentOutputByteCap)$' -bench '^BenchmarkErrandHistory$' -benchtime=3x -count=1)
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

Work branch `feature/verify-errands-upgra-gv4` fast-forwarded to the accepted integration `45ccac2e25bd08fd0a49a32e474f2b4dd3329d28`. Fetched canonical `upstream/main` at `ba954d7853906ad8e395da93dc39542da7e4063d`. The current integration has `1c95f0d8871a964ac44a1b148577cbb1c6cfc0a4` as its merge base with both. Compare to the merge base for an equivalent source baseline. No CI merge-base observation is available.

The populated upgrade fixture reopens each store twice. Both stores retain the unfinished worker frame, pending return identity, and ordinary sibling prompt. The projection restores one anchor per Errand and the task count. The cleanup fence rejects reclaim while writer stop is unverified. A failure in a later display backfill batch rolls back both added columns. A retry preserves exact tool text, including NUL and non-ASCII text, and resumes an existing byte-offset cursor across both stores.

The keyed task-output measurements used a fixed active attempt with 10,000 frames and separately seeded completed Errands. At completed counts 0, 1,000, and 10,000, the 50-row response was 4,145 bytes and the 200-row response was 16,398 bytes on both stores. The oversized escaped fixture produced three chunks and 55,588 response bytes at both limits, with a cursor into the same frame. Visible parent summary batches held 1, 20, and 20 records and used 120, 1,840, and 1,840 bytes. SQLite used the attempt/stream/sequence primary-key range search. PostgreSQL used the same key with 51 and 201 actual SQL rows at limits 50 and 200, respectively, including lookahead. The browser requests 20 output items in ordinary use. The browser measurement fixture requests 50 and 200 through the same endpoint and renders that response using the existing detail surface.

The equivalent SQLite and PostgreSQL ordinary fixtures on matched main and the candidate used two queries and 1,018 serialized bytes for session tabs, two queries and 1,687 bytes for session-summary observations, and one query and 351 bytes for the task detail DTO. Payload hashes, SQLite query plans, and PostgreSQL scan nodes and actual row counts matched after pinning the task timestamps at fixture setup. A SQLite boot comparison through the actual task boot graph used 73 statements and serialized 7,145 bytes on each ref. Payloads matched after normalizing only fixture-generated workspace and summary metadata.

SQLite scan-status replayed the production keyset statement with the SQLite 3.51.1 amalgamation and measured 51 and 201 index visits. PostgreSQL EXPLAIN ANALYZE measured the same key counts. The lookahead carries only a key. At those limits, exact-key payload reads return 50 and 200 rows with 1,050 and 4,200 display bytes respectively, with no transfer of canonical frame data. The Chromium fixture used tool rows and hydrated one record per returned item. It hydrated 1 parent summary at zero completed Errands and up to 11 at nonzero sizes, within the 20-entry visible batch.

**Originating-agent output regression.** An eligible 70 KiB worker frame originally produced a 72,280-byte page at limit 50 on both stores. The revised read takes one bounded keyset page of sequence keys and fetches exact-attempt UTF-8 bytes within the response budget. The focused two-store test reconstructs escaped multibyte output byte-for-byte across continuation cursors. Original failing evidence remains under `../evidence/wo04/cap-*`.

**Task-detail output regression.** The previous query transferred a selected 90,034-byte frame before rendering. The fixed path pages the persisted display bytes under separate source and encoded response budgets. At either page limit, its first response is 55,588 bytes. Source probes on both stores observed four point reads of 8,193 bytes, totaling 32,772 display bytes, including the slice deferred by the response budget. Sparse control frames transfer zero display bytes and still advance the cursor. The exact SQL, executed probes, and original failure are under `../evidence/wo04/*display-source*` and `../evidence/wo04/sqlite-scanstatus-and-source.log`.

**Deleted-origin retention regression.** A cancelled attempt originally retained one output row after confirmed stop, task-row deletion and return retirement. The focused two-store test now prunes that row and its Errand-owned attempt and return rows. Archive retains history, an uncertain wake keeps its evidence, and a stopped worker awaiting release still blocks destructive cleanup. No deleted-origin provider wake was issued. The original fixture and failure remain under `../evidence/wo04/retention-*`.

The original host build and its isolated retry both terminated with exit 143 in `build-e2e-send-now-fixture`. The parent confirmed scope OOMs, took the bounded fixture retry, and routed the two persistence regressions back to this work order. The candidate `79bd3d75160e10f824855eda174691133969fce8` built successfully with the Send Now compiler flags passed directly to Go. The unchanged artifacts passed strict Chromium 23/23 and mobile Chrome 9/9, covering Errands and ordinary Send Now, transient retry, and durable output delivery. SQL guard passed. Exact commands, build digests and raw logs are under `../evidence/wo04/` relative to the checkout.

The live Codex ACP 2.12.1 qualification used bundled Codex CLI 0.172.0 with `gpt-6.1-sol` over ACP stdio on Linux 7.0.12-1-pve x86_64 with cgroup v2. It passed in 273.75 seconds. Worker/parent/sibling files measured 152/120/332 bytes at confirmed stop and 152/136/348 two seconds later. The assigned edit, unrelated dirty bytes, and exact-origin report and admission IDs survived the backend restart. The independent fixture for unavailable placement refused the errand with zero instance starts and still admitted an ordinary task session. See `../evidence/wo04/provider-final.log`.

The full two-store Errand suite passed in 94.243 seconds and store conformance passed in 212.232 seconds, including the previous-stable fixture and required store catalog. The shared delivery descriptor validates the journal owner for an errand attempt. Ordinary delivery-prefix retention rules are unchanged. See `../evidence/wo04/conformance-dual.log`.

### Final integrated rerun

Production source `1958f315a9622cc4f9b398e57a579392cb97fe6e` passed strict Chromium 23/23 and mobile Chrome 9/9 with the same backend artifacts and Vite bundle. Both projects passed ordinary Send Now, transient retry, and resilient delivery. The Errand and HTTP race checks passed in 99.114 and 3.083 seconds. The two-store conformance and previous-stable checks passed in 200.599 seconds. The adjacent SQLite repository race retry passed in 828.914 seconds with a 20-minute limit.

The pinned Codex ACP 2.12.1 and Codex CLI 0.172.0 with `gpt-6.1-sol` passed in 274.14 seconds on the same Linux host. Worker, parent, and sibling files measured 142, 120, and 288 bytes at confirmed stop and 142, 136, and 304 bytes two seconds later. The same canonical message and admission IDs remained after restart, and the placement-refusal control passed.

The table uses SQLite 3.51.1, PostgreSQL 16.16, and local Chromium. The SQL key counts include lookahead and the payload rows are separate point reads. Browser hydration measures resource `responseEnd` to the render mark. Timings are diagnostic. The SQLite benchmark exercised the same limits and all three populations. The full command and artifact receipt is in `../evidence/wo04/handoff.md`.

| Completed | Limit | SQL keys / payload rows | SQL display bytes | Go response bytes | Browser response bytes | Browser rendered rows / text bytes | SQLite / PostgreSQL server time | Browser hydration |
| ---: | ---: | ---: | ---: | ---: | ---: | ---: | --- | ---: |
| 0 | 50 | 51 / 50 | 1,050 | 4,145 | 4,045 | 50 / 1,050 | 1.15 ms / 3.24 ms | 5.4 ms |
| 0 | 200 | 201 / 200 | 4,200 | 16,398 | 15,998 | 200 / 4,200 | 4.65 ms / 8.25 ms | 3.3 ms |
| 1,000 | 50 | 51 / 50 | 1,050 | 4,145 | 4,045 | 50 / 1,050 | 1.02 ms / 3.18 ms | 2.1 ms |
| 1,000 | 200 | 201 / 200 | 4,200 | 16,398 | 15,998 | 200 / 4,200 | 3.31 ms / 8.67 ms | 8.1 ms |
| 10,000 | 50 | 51 / 50 | 1,050 | 4,145 | 4,045 | 50 / 1,050 | 1.28 ms / 3.40 ms | 1.8 ms |
| 10,000 | 200 | 201 / 200 | 4,200 | 16,398 | 15,998 | 200 / 4,200 | 3.35 ms / 8.41 ms | 2.6 ms |

### Review findings at `15438ab6f8`

The fresh review used `15438ab6f86d7f6972f2e3c1c3247e50198855c3` and the same pinned upstream comparison. The mixed two-record page fixture interleaves visible escaped text and oversized control frames. Both stores returned 3, 3, and 2 sequence keys including lookahead, and each page displayed one item. The cursors advanced to the next visible item and exhausted the stream. Serialized pages used 182, 182, and 90 bytes in each store.

At that revision, the database-source and deletion gates were open. SQLite 3.51.1 returned an 8,193-byte slice but allocated 40,012 bytes for a 40,000-byte source and 1,000,012 bytes for a 1,000,000-byte source. The earlier SQL measurements establish the bytes transferred to Go. The review probe measures the additional engine-side materialization.

The two-store deletion probe admitted an Errand report and deleted the task before dispatch. The FIFO row disappeared, the managed receipt stayed accepted, and one Errand remained after restart and the cleanup fence. The cleanup predicate also omitted exact terminal delivery evidence already recognized by wake reconciliation. The once-per-second worker poll scanned retained attempts and took 16, 10,017, and 100,017 SQLite VM steps at 0, 1,000, and 10,000 completed Errands with no pending work.

The accepted Linux ADR's current eligibility wording matches the final single-profile admission and placement-refusal results. Reproduction commands and logs for the three findings are in `../evidence/wo04/handoff.md`. The parent owns routing and integration.

### Integrated verification

The clean runtime revision `e24c68efc2e7d19ce4d41496f6efd5f5f2d83f39` closes the three findings above. Review used the same fetched upstream pin `ba954d7853906ad8e395da93dc39542da7e4063d` and actual comparison merge base `1c95f0d8871a964ac44a1b148577cbb1c6cfc0a4`. No PR merge base is available.

- SQLite 3.51.1 allocated at most 8,204 bytes per allocation for a stored display chunk from a 1,000,000-byte display. At each history size, the 50/200-row browser requests scan 51/201 sequence keys including lookahead, fetch 50/200 payload rows in the small-frame fixture, and transfer 1,050/4,200 text bytes. The PostgreSQL 16 key scan was index-only with zero heap fetches in the source probe. Lookahead transfers zero payload bytes. The mixed small page advances over non-displayable frames with 3/3/2 keys, one visible item per page and 182/182/90 serialized bytes.
- On both stores, the upgrade restores two historical parent entries and `errand_count=2`, preserves the original ordinary session/prompt and unfinished worker and return, and replays without duplication. Direct task deletion, archive then deletion, and session then task deletion retire definitely unattempted returns, retain exact terminal acceptance, and preserve evidence for a wake with unconfirmed acceptance. Archive keeps history. SQLite's idle poll uses 39/43/43 VM steps at 0/1,000/10,000 attempts, and PostgreSQL uses the partial indexes at scale.
- The production backend and dependent fixtures rebuilt. The unchanged agentctl and 6 GiB/two-Rayon-thread web build were reused. First boot and restart passed on both stores. Single-worker Chromium passed 23/23 and mobile Chrome passed 9/9 with the same artifacts, including ordinary Send Now, transient retry and resilient delivery. The browser received 4,045/15,998 bytes at limits 50/200 for all six scale cases, hydrated 50/200 rows, and rendered 1,050/4,200 text bytes. Hydration took 1.8–5.1 ms across the six cases. The visible parent summary batch held 1–11 records and used 121–1,380 bytes.
- The ordinary repository comparison ran again on this runtime revision and the pinned merge base. Both stores matched at 2/2/1 statements and 1,018/1,687/351 serialized bytes for tabs, summary observations and task detail. The payload hashes and query plans also matched. The earlier full SQLite boot comparison recorded 73 statements and 7,145 bytes on each ref.
- Codex ACP 2.12.1, CLI 0.172.0 and `gpt-6.1-sol` passed again in 283.61 seconds on the qualified Linux x86-64 host with cgroup v2. At stop and two seconds later, the worker stayed at 154 bytes while parent/sibling advanced from 128/314 to 144/330. The original report and admission IDs survived restart. A host without protected writer placement refused before allocation and still admitted an ordinary session. The accepted Linux ADR and public eligibility wording match those results.

Review at `e24c68efc2` found that SQLite allocated 1,000,012 bytes to return 8,193 bytes from a canonical frame. Both output paths issued per-frame payload queries. The origin list and outcome counters also needed implementation. Native PostgreSQL upgrade, restart and MVCC checks passed. The separate frozen-binary dump/restore harness requires Docker, which was unavailable.

From the WO04 workspace at the verified runtime revision, the task-local reproduction commands are:

```bash
bash ../evidence/wo04/verify-scope bash ../evidence/wo04/run-reopen-store-gates
bash ../evidence/wo04/verify-scope bash ../evidence/wo04/run-reopen-final-local
WO04_REUSE_BUILT_ARTIFACTS=1 bash ../evidence/wo04/verify-scope bash ../evidence/wo04/run-reopen-artifacts
bash ../evidence/wo04/verify-scope bash ../evidence/wo04/review-agent-frame-source
```

The scripts use the shared verification lock and an isolated resource cap. Logs, exact invoked commands and build digests are recorded in `../evidence/wo04/handoff.md`.

### Final combined qualification

The delivery branch integrated the origin list from `80c433a160`, outcome counters from `46e25317ab` and bounded output paging from `5a52031371` at `c542f47ab1dd9ad8d94146c516d71d47e6c95e75`. On the paging correction, SQLite’s largest measured raw chunk allocation was 8,204 bytes for 40 KB and 1 MB canonical frames. Both SQLite and PostgreSQL needed three output statements per route for pages of 50 and 200 rows. PostgreSQL used exact-key lookups. The parent reran authentication and cursor replay, the MCP tool catalog, counter transitions, journal gaps and deletion receipts after integrating the corresponding changes.

On the combined tree the merge-sensitive race suite passed on SQLite and PostgreSQL, as did traced paging, queue purge, MCP and HTTP checks, and SQL guard. The production backend reported the exact combined commit. An initial build-wrapper provenance check exited nonzero after compiling the binaries. The separate provenance check verified the embedded revision and artifact digests. Both databases returned HTTP 200 on first boot and after restart. Strict Chromium passed 23/23, and mobile Chrome passed 9/9.

The first live run on that build completed both the edit and cancellation. The worker stayed at 126 bytes over the two-second observation, while the parent advanced from 102 to 118 bytes and its sibling from 288 to 304. Both return receipts were present. The test timed out waiting for an ordinary control turn to finish before restarting the backend. That run supplies no post-restart readback.

A fresh fixture on the same binaries passed the full provider test in 269.66 seconds. With the worker stopped at 170 bytes, parent and sibling output advanced from 134 and 332 bytes to 150 and 348. The backend restarted and both original canonical message IDs, admission IDs and stop receipts matched. The initiating session retrieved the cancelled and succeeded states. The fixture ended with exactly two ordinary sessions. The placement refusal control and final backend and web artifact digest checks passed.

The comparison for ordinary queries uses `1c95f0d8871a964ac44a1b148577cbb1c6cfc0a4`. A separate Git trial merge against fetched upstream `dcdb90bae7830b7ca693d931c4ad89ff98ce2736` completed without conflicts. The final acceptance runs used the pinned delivery source above. The Docker-dependent frozen-binary PostgreSQL dump/restore harness was skipped. Native PostgreSQL populated upgrade, rollback, replay, production boot and restart all passed.
