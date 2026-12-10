---
created: 2026-11-26
status: implemented
requirements:
  - REQ-TASKS-ERRANDS-001
  - REQ-TASKS-ERRANDS-002
  - REQ-TASKS-ERRANDS-003
  - REQ-TASKS-ERRANDS-004
  - REQ-TASKS-ERRANDS-005
  - REQ-TASKS-ERRANDS-006
  - REQ-TASKS-ERRANDS-007
system_design:
  - ../../specs/tasks/system-design/errands.md
legacy_specs: []
---

# Implementation Plan: Errands v1

## Overview

Deliver one parent-issued brief in the task's existing checkout, independently inspectable and cancellable, with one evidenced return to the exact originating session. The first contribution supports one qualified Codex ACP profile on Host Worktree. The parent integrates the four work orders onto one feature branch. See the [requirements](../../specs/tasks/requirements/errands.md), [design](../../specs/tasks/system-design/errands.md) and [ownership ADR](../../decisions/2026-11-26-independent-errand-runtime-owner.md).

**Delivery status.** All five local handoffs are integrated. The combined production source at `c542f47ab1` passed the two-store, desktop, phone and live Codex qualification, including original-session readback after restart. [Final verification and limitations](task-04-regression-and-scaling.md#final-combined-qualification)

**Verified scope.** A parent started an errand in its dirty Host Worktree, received one report and continued editing. In a separate cancellation run the worker stopped while the parent and sibling kept writing. This qualifies the single-user Linux host and concrete Codex ACP profile described in the [Linux containment decision](../../decisions/2026-12-03-linux-errand-writer-containment.md). The [integrated verification results](task-04-regression-and-scaling.md#integrated-verification) cover recovery, database upgrades, desktop and phone interaction, and bounded history.

**Done means:** a real Host Worktree worker uses tools in a dirty checkout, emits no ordinary session output, returns once, and stops its writers without stopping its parent/sibling; recovery, desktop/phone entry, populated database upgrades, and fixed-page history measurements then pass. **Not doing:** manual or nested launch, follow-up conversations, isolated patches, automatic commits/PRs, or other executors.

| Decision | Status | Recommendation and reason |
| --- | --- | --- |
| Source base | Verified | Fresh task branch fast-forwarded to canonical `da5492db9ae2e24188a3cc4583cb721c5ce322b8`; no prototype code imported. Target `kdlbs/kandev:main`. |
| Independent owner | Accepted | New typed errand owner and projection adapter. Office/task-session identities cannot safely stand in for it. |
| Shared checkout | Confirmed | Task owns the environment; register an attach-only worker under its cleanup fence. File assignments coordinate edits. |
| Reliable return | Verified | Immutable outbox plus server-owned managed FIFO input; pin task/session/incarnation and preserve ordinary barriers. |
| Profile and stop | Qualified on Linux | Default compatible parent profile, explicit override wins. Advertise only Host Worktree/profile shapes with proven output and exact-worker stop. Unknown stop evidence stays unresolved. |

```mermaid
flowchart LR
  P[Parent MCP] --> E[Errand service]
  E --> A[Task attachment fence]
  A --> W[Worker runtime]
  W --> T[Errand output and outcome]
  T --> Q[Origin session FIFO]
  Q --> P
  U[Desktop or phone] --> T
  U --> E
```

| Order | Slice | Tier | Public seam and verification gate | Status |
| --- | --- | --- | --- | --- |
| 1 | [Host Worktree](task-01-host-worktree.md) | T3 | Authenticated start/get/cancel, actual tool worker, dirty checkout/live sibling, isolated output/journals, once-only return. `TestErrandHostWorktree*` and schema conformance. | runtime verified at `a686e440f7`, list at `442cb89d66` |
| 03a | [First contributor interaction](task-03-parent-entry.md) | T2 | Inspect and cancel from the parent on desktop and phone. Show what a real report helped the parent decide. Capture this evidence for the final PR description. | verified at `40fb65455e` |
| 02 | [Identity and recovery](task-02-recovery-and-return.md) | T3 | Restart real stores/services, stale allocation, missing-runtime stop, immutable A/B returns, queue barriers and receipts. `TestErrandRecovery*` / `TestErrandReturn*`. | recovery verified at `e8de1e291c`, counters at `99732ea782` |
| 03b | [Recovery states and accessibility](task-03-parent-entry.md) | T2 | Exercise return and reconnect states against the integrated backend and finish the desktop/phone acceptance cases. | verified at `45ccac2e25` |
| 04 | [Regression and scaling](task-04-regression-and-scaling.md) | T2 | Integrated desktop/phone runs, adjacent lifecycle callers, SQLite/PostgreSQL upgrade, 0/1,000/10,000 fixed-page measurements. | paging integrated at `c542f47ab1`. Combined qualification passed. |

Work order 03 spans two handoffs. Record its first usable interaction before beginning recovery. Keep the work order open through its second handoff. After verification through 04, the parent hands over the integrated branch, SHA, checks, limitations and proposed PR text. All pull requests, including drafts, remain unopened. The original November 26 package is preserved at `68573ca360`; the delivery branch starts from canonical main `b581c31ac5`.

## Scope and constraints

Start from the canonical task checkout, preserve all user changes, and never import prototype implementation by merge, cherry-pick, or copy. The task-creation base was `cd9311560732ff4f744e1c65df273ba5d71ade41`; the first launch found a clean branch there, fetched upstream, and advanced exactly 24 upstream commits with no branch-only commits. Actual design HEAD and merge base are `da5492db9ae2e24188a3cc4583cb721c5ce322b8`.

The exploration task `553c9e11-3093-40aa-96c0-d4b3440c6713` is product context. Its typed-session performance/receipt/stop failures are historical observations to reproduce as distinct regression cases, not candidate results. Re-fetch upstream before implementation and delivery, record the actual merge base, and revalidate affected contracts if upstream moved.

## Technical approach

### 1. Host Worktree proof

Add `internal/errands` records/service, authenticated MCP entry, backend runtime/attachment composition, independent journal/inventory identity, durable errand output adapter, structured terminal report, immutable return, and exact-worker stop. Extract only the canonical attach resolver needed from `orchestrator/executor/executor_environment_reuse.go`; preserve `WorkspaceReuseRequired` and generation/cleanup fencing. Do not create a worker `TaskSession`, borrow the parent's execution ID, or reuse the shared environment as a journal key.

Test authenticated public start/get/cancel with real SQL and the candidate runtime. First establish the protected Linux launch and stop boundary in the disposable fixture. Exercise allocation races deterministically, then run one real Codex ACP profile for the successful edit/report and a second attempt for mid-edit cancellation. Capture the typed stop receipt and continuing parent/sibling writes. Hold readiness to prove that start returns a usable ID and retry a lost start response without launching two editors. The first successor is 03a, after the parent verifies the complete gate and integrates the accepted commit.

Prove zero worker session rows, ordinary projections and summary rebuilds, distinct journal identities and one original-session report. Stop if this needs session rows, environment teardown, unresolved writer-stop/launch ownership, or unavailable real-provider evidence.

### 2. Durable identity and return

Reopen fresh services at allocation/bind, terminal/outbox, queue receipt and provider acceptance crash boundaries. Add owner-fenced retries and joinable workers; v1 never repeats an uncertain edit in a new execution. Queue admission uses a new internal managed-input origin and service identity; it does not use peer-message sender receipts or plugin installation admission.

Once-only return means one stable canonical parent report row and one identified FIFO receipt committed at admission; dispatch reuses that message ID. Provider acceptance is separate: reconcile the original submission through its journal/receipt or use proven idempotent submission. If provider delivery cannot be established, show wake uncertain while keeping the report visible and never issue an unproved second prompt. Inspect a blocked report's evidence again after restart.

### 3. Daily-use parent entry

Add a lightweight provider-history-excluded `errand_ref` anchor, bounded API/view model and parent renderer, desktop side detail and phone full-height detail. Share domain hooks and action semantics. Localize all copy; inspect/cancel authorization differs correctly for the originating agent, sibling agent and authorized user. Full UI composition is postponed until the first proof holds, but no runtime-only workaround is a substitute for the final user surface.

### 4. Regression and scaling

Measure equivalent pinned-main and candidate fixtures and build the integrated production artifacts once. Run broader adjacent runtime/Office/session/queue tests because shared owner seams changed. Rehearse populated database upgrades through required-store conformance and the explicit-tag fixtures; release upgrade scripts are CI-main-only and must not be invoked locally by faking CI variables.

### Compatibility matrix

| Shape | Intended behavior | Evidence and fallback |
| --- | --- | --- |
| Linux Host Worktree, one concrete Codex ACP profile, protected per-attempt cgroup v2, authenticated durable stream | Qualified v1 path | Task 01 proves scoped stop, edit and return. Task 04 repeats the same host/profile qualification on the integrated tree. |
| Linux Host Worktree lacking protected per-attempt control or complete coverage of the profile's writers | Profile unavailable | Task 01 checks visible rejection before a worker starts. Loss of proof after allocation keeps the stop unconfirmed and the checkout attached. |
| Host Worktree, compatible dynamic parent profile | Resolve once and pin concrete choice | Task 02 selector/retry tests; no fallback to a different provider on uncertain dispatch. |
| Background-writing provider tools | Track work past foreground end, stop exact owned writers | Tasks 01/02 background-writer cases; unknown/escaped writers cannot yield cancelled. |
| SSH, Local, Docker, Kubernetes, plugin/remote executor | Unsupported in v1 | Reject before allocation, no new checkout. |
| Missing identified-submission reconciliation, durable journal or stop proof; interactive-only profile | Ineligible | Named failure, no silent session-based fallback. Later loss of evidence leaves wake/stop uncertain rather than resubmitting. |

## Constraints and review focus

1. **Allocation racing cleanup:** a worker allocated after cancel/archive/generation transfer must be bound to its original token and stopped before environment release; no prompt starts. Task 01 cleanup race, Task 02 crash matrix.
2. **False stop:** missing runtime, turn-end, disconnected stream, or lost callback is not writer-stop evidence; parent and sibling must continue. Tasks 01/02 exact-instance and background-writer cases.
3. **Identity collision:** empty task session plus shared environment must not share a launch slot, journal, cursor, submission, event subject or terminal payload. Task 01 two-worker identity, Task 02 stale attempts/frames.
4. **Lost return acknowledgment:** A's receipt replay must return A after B completes, with Auto-merge on/off, queued user input, queue full, question/permission and manual-stop barriers. Task 02 public return matrix.
5. **Hidden history cost:** bounded UI is insufficient if SQL reads whole histories. Task 04 records query plans, rows read/materialized, payload bytes and hydration separately.

## ASCII UI preview

UI-01: Desktop parent entry and opened detail; maps to AC-006.1, .2 and .3. The parent conversation remains visible; the detail header/footer are fixed and output is the sole detail scroll region.

```text
Parent conversation                  | Errand detail                    [Close]
-------------------------------------+-----------------------------------------
Trace retry failure                  | Trace retry failure
Profile: selected model  Running     | Running | Return pending
[Inspect] [Cancel]                   | Brief | Profile | Assigned paths
                                     +-----------------------------------------
...parent continues...               | Worker output (read only, paged)
                                     | > tool call / observed result
                                     | [Load more]
                                     +-----------------------------------------
                                     | Partial edits may remain       [Cancel]
```

UI-02: Phone detail, opened by tapping the same parent entry; maps to the same ACs. Follow the dedicated mobile task layout and task-switcher header/focus conventions, not a squeezed side sheet.

```text
[Back]                Errand
Trace retry failure
Profile: selected model
Stop unconfirmed | Return pending
-----------------------------------
Brief and evidence
Worker output (one scroll region)
Known touched files
Reason: worker contact lost
[Retry output] [Load more]
-----------------------------------
Partial edits may remain
[Retry stop]        (safe area)
```

UI-03 · Agent task reference, desktop hover or keyboard focus (AC-TASKS-ERRANDS-006.4). On a phone, tap the reference once to see the count in the destination task details.

```text
Post-deploy log summary
[In progress]  [1 session]  [2 errands]
```

Structural requirements: desktop preserves parent context; phone uses dynamic full viewport height, one output scroll owner, Back/focus restoration, safe-area clearance and 44 px actions. Illustrative spacing and copy are not pixel specifications. Starting/empty output uses a waiting placeholder; blocked shows evidence and decision without a reply box; failed page loads offer Retry; denied access clears data; terminal state removes cancel; pending/unavailable return remains distinct from worker outcome.

## Tests and E2E tests

The test names/paths below are planned additions, not existing passing tests. Detailed commands, owned files, AC IDs and results belong to each work order.

| AC suffix (prefix AC-TASKS-ERRANDS-) | Planned evidence | Order |
| --- | --- | --- |
| 001.1-.3, 002.1-.3, 003.1-.2, 005.1-.2 | `backendapp/errands_host_worktree_test.go:TestErrandHostWorktree`, MCP integration assertions, real writer fixtures | 01 |
| 001.2-.3, 002.3, 003.3, 004.1-.3, 005.1-.3 | `backendapp/errands_recovery_test.go:TestErrandRecovery`; `errands_return_test.go:TestErrandReturn`; queue public seam | 02 |
| 006.1-.3, 007.1 | `hooks/use-errands.test.ts`; `e2e/tests/chat/errands.spec.ts` (`chromium`), `mobile-errands.spec.ts` (`mobile-chrome`); authenticated user/agent endpoints | 03 |
| 007.2-.3 and integrated 001-006 | `backendapp/errands_scaling_test.go`; `errands/repository/sqlite/upgrade_test.go`; adjacent suites and ordinary retry E2E | 04 |

## Work orders

- [x] [Task 01: Host Worktree launch, report and stop](task-01-host-worktree.md)
- [x] [Task 02: Identity, recovery and original-session return](task-02-recovery-and-return.md)
- [x] [Task 03: Desktop and phone parent entry](task-03-parent-entry.md)
- [x] [Task 04: Regression, upgrades and bounded history](task-04-regression-and-scaling.md)

## Risks and review decisions

The task owns its checkout. The errand owns its worker and report, and the shared runtime verifies when its writers have stopped. The qualified configuration trusts ordinary processes under the same operator account. Uncertain stops keep the attachment in place, and uncertain dispatch retains the original receipt for reconciliation.

## Verification results and ledger

- 2026-11-26: clean preflight, canonical fetch/fast-forward and ancestry verified at `da5492db9ae2e24188a3cc4583cb721c5ce322b8`; requirements, design, proposed ADR and work orders prepared. Production implementation and permanent tests have not started.

- 2026-11-26: specification catalog validation, all specification lint and 36 linter tests passed; PR-documentation preflight recognizes the docs-only diff and validates all four work-order reference graphs against a planned production seam. Introduced Markdown links, whitespace and diff checks passed.
- 2026-11-26: fresh-context cold critic initially requested a concrete provider proof in Task 01 and an explicit once-only parent message/receipt boundary; both were added. Closure verdict: READY for design review. Runtime evidence remains pending.
- 2026-11-26: the task-system index retains three broken links already absent at the exact upstream base (bounded-session-history requirement/design and external-id-idempotency-operations design); no introduced link is broken. These unrelated index issues were left in place.

- 2026-12-03 — Child 01 at `41947b8ec3` passed journal/inventory checks. Its real ACP 2.12.1 writer-stop probe failed the process-group coverage assertion. The proposed Linux proof is pending review. All public Host Worktree acceptance evidence and downstream implementation gates remain open.

- 2026-12-10 — Five local handoffs integrated in dependency order. The pinned real provider, both SQL stores and the desktop and phone suites passed on `e24c68efc2`. The [final work order](task-04-regression-and-scaling.md#integrated-verification) records the release evidence and the Docker harness limitation.

- 2026-12-10 — Final runtime `c542f47ab1` passed the merged list, counters, paging, build, database, browser and live provider checks. The unchanged-source provider retry passed in 269.66 seconds. The frozen-binary PostgreSQL dump/restore harness requires Docker and was skipped.
