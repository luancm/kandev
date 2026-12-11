---
id: "02-recovery-and-return"
title: "Recover original execution and immutable parent returns"
status: completed
wave: 3
depends_on:
  - "01-host-worktree"
plan: "plan.md"
requirements:
  - REQ-TASKS-ERRANDS-001
  - REQ-TASKS-ERRANDS-002
  - REQ-TASKS-ERRANDS-003
  - REQ-TASKS-ERRANDS-004
  - REQ-TASKS-ERRANDS-005
  - REQ-TASKS-ERRANDS-007
acceptance_criteria:
  - AC-TASKS-ERRANDS-001.2
  - AC-TASKS-ERRANDS-001.3
  - AC-TASKS-ERRANDS-002.3
  - AC-TASKS-ERRANDS-003.3
  - AC-TASKS-ERRANDS-004.1
  - AC-TASKS-ERRANDS-004.2
  - AC-TASKS-ERRANDS-004.3
  - AC-TASKS-ERRANDS-005.1
  - AC-TASKS-ERRANDS-005.2
  - AC-TASKS-ERRANDS-005.3
  - AC-TASKS-ERRANDS-007.1
  - AC-TASKS-ERRANDS-007.3
system_design:
  - ../../specs/tasks/system-design/errands.md
---

# Task 02: Recover original execution and immutable parent returns

## Summary

Prove the original execution, transcript and immutable report survive service restart and uncertain transport. Keep each return bound to its original session/incarnation and never replay an uncertain edit or reroute a result to a replacement parent.

## In scope

- Recover indexed active attempts and due outbox rows using exact owner, allocation, execution, environment generation, stream, submission and receipt identity. Join service workers during shutdown; admission outlives a disconnected start caller but no old worker can borrow a successor's context.
- Preserve raw output/cursor durability and replay gaps through fresh services, retain unknown stop evidence, and fence archive/delete/transfer races and provider detach.
- Complete the managed-input internal adapter, bounded queue admission, exact-origin notifier/drain, report provenance and non-mergeability. Reconcile the exact receipt after lost acknowledgment before any retry. Handle queue clear/removal as a visible disposition, not permission to redeliver.
- Pin requested/logical/concrete profiles on retries, including compatible dynamic selection. Validate worker tool restrictions and terminal blockers without creating a user question barrier on the parent.

## Out of scope

New executor support, interactive worker recovery, auto-retrying an uncertain edit, new queue policy, primary-session fallback, or rendered UI.

## Acceptance

1. `TestErrandRecovery` closes/reopens stores and services at reserve/allocation/bind, prompt dispatch, journal projection, candidate report, stop proof and terminal/outbox commit. Recover the same ID/evidence or expose uncertainty; no duplicate edits, late allocations, stale frame effects, successful false stop, or environment cleanup while a writer is unresolved.

   For Linux, reopen once with the exact manager and retained domain handle, once after the stop receipt is committed but its release acknowledgment is lost, and once with a replaced manager or reused domain name before proof. Expect the same receipt in the first two settled cases. In the last case, preserve `stop_unconfirmed`, the attachment and the successor's ability to write.
2. `TestErrandReturn` loses A's queue acknowledgment, completes B, restarts delivery and replays A; A and B retain their own payload/digest/receipt and one stable canonical parent report row each, committed with their FIFO admissions. Dispatch reuses that message ID. Repeat with Auto-merge on/off, queue full, user input interleaving, acquisition timeout before dispatch and lost provider acceptance after dispatch. Reconcile the exact identified submission; if provider handoff remains unknown, show wake uncertain without another prompt. Question/permission/manual-stop barriers, queue clear, archived task and unavailable/replaced origins never trigger silent wake, reroute or redelivery.
3. Task/session/profile authority is preserved across reconnect, changed incarnations and deletion. Completion/cancel choose one outcome, stale return/stop claims cannot change successors, and partial evidence remains inspectable while cleanup is pending. Retire blocked worker interactions without executing the protected action, then reopen fresh services and inspect the same blocked report and evidence.

## Verification

```bash
(cd apps/backend && go test -trimpath -race ./internal/backendapp ./internal/errands/... -run 'TestErrand(Recovery|Return|TerminalRace|Profile|Authorization|Cleanup)' -count=1)
(cd apps/backend && go test -trimpath -race ./internal/orchestrator ./internal/orchestrator/messagequeue ./internal/mcp/handlers -run 'Test.*(Errand|ManagedInput|SessionAdmission|MessageTask)' -count=1)
(cd apps/backend && KANDEV_TEST_POSTGRES_DSN="${KANDEV_TEST_POSTGRES_DSN:?set an isolated PostgreSQL test DSN}" go test -trimpath -race ./internal/errands/... ./internal/backendapp -run 'TestErrand(Recovery|Return|TerminalRace|Cleanup)' -count=1)
git diff --check
```

Format and lint explicit changed Go paths once at the slice gate. If implementation changes SQL/schema beyond Task 01, also rerun its sqlguard and store-conformance commands with SQLite and PostgreSQL. Unit red/green loops run only the failing named case without race.

## Files likely touched

- `apps/backend/internal/errands/` recovery, terminal arbitration, return, cleanup and SQL adapters.
- New `apps/backend/internal/backendapp/{errands_recovery_test.go,errands_return_test.go}` with real SQL/runtime seams and injected transport fault points.
- `apps/backend/internal/orchestrator/{managed_input_lifecycle.go,event_handlers_agent.go}` and internal queue wake/dispatch adapter; preserve existing admission lock order.
- `apps/backend/internal/orchestrator/messagequeue/` internal origin/receipt, reservation, clear/merge guards and focused tests.
- Owner-specific runtime recovery and errand MCP/profile authorization added by Task 01; task archive/delete/transfer cleanup integration.

## Dependencies and inputs

Start from the integrated Task 01 live-provider proof and the first contributor interaction in Task 03 (03a). Task 03 resumes its recovery-specific acceptance after this order. Read the design's Parent return, Persistence and recovery, Stop evidence and Authorization sections, the bounded-session admission design, managed-input occurrence/recovery tests and `managed_input_lifecycle.go` acceptance reconciliation.

## Lifecycle evidence matrix

| Scenario | Invariant and AC suffix | Test family |
| --- | --- | --- |
| Stop and reattach | Unknown predecessor stays unresolved; .005.1/.005.3 | Recovery |
| Restart before/after external effects | Same attempt/stream/submission; .002.3/.005.3 | Recovery |
| Duplicate/stale result | Immutable A/B receipts; .003.3/.004.2 | Return |
| Cancel/archive/delete/ownership change | No late writer or successor mutation; .002.3/.005.2 | Cleanup/TerminalRace |
| Concurrent returns/user input/Auto-merge | FIFO and user barriers; .004.1/.004.2 | Return |
| API/MCP/runtime event/queue notifier | One identity and authority; .007.1 | Authorization/Return |

## Risks

The managed-input storage is reusable but its plugin-facing service is installation-scoped; do not weaken that policy to reach ordinary parents. Queue admission success and provider acceptance are different receipts. Missing PostgreSQL, restart or after-dispatch evidence leaves this slice pending.

## Parallelism

`sequential`

## Results

The [recovery delta](#recovery-delta-after-the-second-review) closes the four findings at `b1e4ff346f`. The parent owns integration and the 03b handoff.

All seven reopened review findings have local fixes on `feature/recover-errands-and-h66`. Commit `e7a93e09bb` handles exact-origin return and protocol negotiation. Commit `94d7649021e614bac400bd9ec98ab133b91c7596` implements protected terminal replay and original-attempt retries. Both passed local verification and hooks. The parent owns integration. The reopened matrix and commands are in the final section.

Work ran on `feature/recover-errands-and-h66` from the reviewed integration `40fb65455e39aa14c74a4f65b02a98db3c4d223a`. The parent owns integration. Local commits `3e86d97499033078a6280d123593865da2926eb9` and `f608a8e6c8758df7a664af21cab4fef83c5265c6` recover FIFO readiness and publish compact entries and canonical reports from their source transactions. Commit `1364aa87564b52d6465b4531b85611fe547626f4` implements protected reattachment, policy drain, pinned profile selection, dispatch fencing and wake recovery. All implementation commit hooks passed.

| Scenario | Evidence |
| --- | --- |
| Original attempt and projection | Fresh services reopened the original stores and reused the execution, submission, stream and committed cursor. Duplicate frames, gaps and foreign submissions did not add output. At the allocation and bind boundaries, the worker retained uncertainty or stopped the authenticated original allocation. It issued no replacement prompt. |
| Stop, terminal arbitration and policy | Cancellation raced report acceptance on SQLite and PostgreSQL. One outcome and outbox row survived. Loss of the release acknowledgment retried release against the stored stop receipt. Active and recovered Host Worktree inventory used the attempt owner and exact stop boundary, released the checkout and queued the cancellation report to its original parent. Unreachable runtime retained the checkout and exposed `stop_unconfirmed`. New allocations require the authenticated peer to advertise the boundary-checked stop operation. |
| Protected writer | The qualified Linux Codex writer continued to append after generic instance deletion and stale-manager stop were rejected. Matching stop froze it at 6 bytes, events inode 789367. The test inspected kernel membership and verified that the file stayed frozen. |
| Immutable A/B and bounded FIFO | Both stores kept distinct payloads, digests and canonical message IDs after A's lost queue acknowledgment, intervening user input, B's completion, service restart and replay of A. Auto-merge on and off gave the same order. Full queue and a held session admission lock admitted no extra entry. |
| Admission barriers and disposition | Busy, stopped, pending-permission and pending-question origins could not dispatch. Ready origins could. After settlement, archiving the task, replacing the incarnation, or deleting the session left the report inspectable and the FIFO empty on both databases. Clear and individual removal retained the original report and recorded `user_removed`. Unidentified external acceptance remained uncertain after reopening. Terminal evidence from another incarnation could not promote it to accepted. |
| Live idle origin | Real Codex ACP and two Chromium contexts observed the compact entry, backend crash, original attempt reattachment and one canonical report. One context disconnected before completion and automatically hydrated on reconnect. Both saw the result without a user request. The idle parent accepted submission for receipt `cdc209a8-5c00-4c35-970d-ecaad4b1c897`. The worker start counter remained one. |
| Live busy origin and lost provider acknowledgment | The report appeared once on both pages of the originating conversation while the original parent was busy, with zero return submissions at that point. On idle the same parent received its identified prompt. A deliberate SQL failure prevented recording the managed acceptance link. The exact delivery submission completed, the managed receipt remained uncertain, and another backend restart preserved the turn count and empty FIFO. Receipt `52a17195-a812-4f15-92c7-2c910e55d5b6`. |
| Profile selection | The parent recorded the compatible subset at `1d945a535a`. Explicit qualified concrete selection wins. Omitted or matching logical selection can reuse the verified pinned concrete profile and model. Missing, ambiguous, ineligible or fresh dynamic selections fail before allocation. A replay after routing changes retains the original binding and does not advance parent routing generation. Pre-binding rows retain their historical concrete choice after upgrade. |
| Worker restrictions | The permission workflow retired the blocked request and rejected late approval. Reopening yielded the same report and original protected file bytes. The parent received one report and no worker permission barrier. |

The browser check used the integrated 03a Chromium UI from its existing distribution. Same-epoch publication used the transient revision receipt from the original insert. After an epoch change the existing conversation subscription supplied its bounded authorized snapshot. SQLite backed the live browser and provider fixtures. Separate real-store tests covered SQLite and isolated PostgreSQL 16.

### Verification commands

Commands ran from `apps/backend` unless stated otherwise. The shared lock serialized the heavy jobs. The evidence directory is a sibling of the checkout in this Kandev task workspace.

```sh
evidence=$(cd ../../../evidence/wo02 && pwd)
pgroot=$(cat "$evidence/pgroot")
export KANDEV_TEST_POSTGRES_DSN="postgresql:///postgres?host=$pgroot/socket&port=55439"
verify() {
  high=$1 max=$2 target=$3
  shift 3
  flock /tmp/kandev-errands-mvp-verify.lock systemd-run --user --scope --quiet -p MemoryHigh="$high" -p MemoryMax="$max" -p MemorySwapMax=256M -p CPUQuota=200% env GOMAXPROCS=2 GOMEMLIMIT="$target" GOFLAGS=-p=1 "$@"
}
verify 6G 8G 4GiB go test -trimpath -race -count=1 ./internal/errands/... ./internal/backendapp ./internal/agent/runtime/lifecycle ./internal/agentctl/server/instance ./internal/agentctl/server/process ./internal/task/repository/sqlite -run 'TestErrand|TestExecutorPolicy|TestPolicyRejects|TestCurrentTurnAuthority|TestListPendingInteractions'
verify 9G 10G 6GiB go test -trimpath '-gcflags=github.com/kandev/kandev/internal/orchestrator=-N -l -c=1' -race -count=1 ./internal/orchestrator ./internal/orchestrator/messagequeue ./internal/mcp/handlers -run 'Test.*(Errand|ManagedInput|SessionAdmission|MessageTask|CheckQueueAdmissionReadiness)'
flock /tmp/kandev-errands-mvp-verify.lock systemd-run --user --scope --quiet -p MemoryHigh=3G -p MemoryMax=4G -p MemorySwapMax=256M -p CPUQuota=175% env GOMAXPROCS=2 GOMEMLIMIT=1GiB GOFLAGS=-p=1 go test -trimpath -race ./internal/persistence/storeconformance ./internal/persistence/requiredstores -count=1
flock /tmp/kandev-errands-mvp-verify.lock env GOMAXPROCS=2 GOMEMLIMIT=2GiB GOFLAGS=-p=1 go test -trimpath -race -count=1 ./internal/errands -run '^TestErrandReturnRetiresUnavailableOrigin$'
flock /tmp/kandev-errands-mvp-verify.lock env GOMAXPROCS=2 GOMEMLIMIT=1GiB GOFLAGS=-p=1 go run -trimpath ./cmd/sqlguard ./internal
bridge=/tmp/wo01-close-48qEIT1R/bridge/node_modules/.bin/codex-acp
web=/home/luancm/.kandev/tasks/make-errands-usable_esg7y61d/kandev/apps/web/dist
flock /tmp/kandev-errands-mvp-verify.lock systemd-run --user --scope --quiet -p MemoryHigh=3G -p MemoryMax=4G -p MemorySwapMax=256M -p CPUQuota=150% env GOMAXPROCS=2 GOMEMLIMIT=1GiB GOFLAGS=-p=1 KANDEV_TEST_USER_SYSTEMD=1 KANDEV_TEST_PINNED_CODEX_ACP="$bridge" go test -trimpath -race ./internal/agentctl/server/instance -run '^TestProtectedCodexInstanceStop$' -count=1 -v
verify 6G 8G 4GiB env KANDEV_TEST_ERRAND_WEB_DIST="$web" KANDEV_ERRAND_LIVE_AGENT=codex-acp KANDEV_TEST_PINNED_CODEX_ACP="$bridge" go test -trimpath -race -count=1 -timeout=15m -v ./internal/backendapp -run '^TestErrand(RecoveryRetainedCodex|ReturnLostProviderReceipt)$'
verify 6G 8G 4GiB go test -trimpath -race -count=1 ./internal/errands/... ./internal/backendapp ./internal/agent/runtime/lifecycle ./internal/agentctl/server/api -run 'TestErrand|TestExecutorPolicy|TestPolicyRejects|Test.*WriterBoundary'
flock /tmp/kandev-errands-mvp-verify.lock systemd-run --user --scope --quiet -p MemoryHigh=10500M -p MemoryMax=11500M -p MemorySwapMax=256M -p CPUQuota=200% env GOFLAGS="-trimpath -p=1 '-gcflags=github.com/kandev/kandev/internal/orchestrator=-N -l -c=1'" GOMAXPROCS=2 GOMEMLIMIT=6GiB golangci-lint run ./internal/agent/runtime/agentctl ./internal/agent/runtime/lifecycle ./internal/agentctl/server/api ./internal/agentctl/server/instance ./internal/agentctl/server/process ./internal/agentctl/types ./internal/backendapp ./internal/errands ./internal/orchestrator ./internal/orchestrator/messagequeue ./internal/task/repository/sqlite ./internal/task/repository/turnsql --new-from-rev=93c6a72a1d639120817c3192624a4cc93eded058 --timeout=18m --concurrency=2
```

The live idle and busy scenarios passed twice. On the final implementation they passed in 104.75 s and 101.25 s respectively. The final live run is in `../evidence/wo02/provider-confirm.log` and includes the attempt, execution, stream and submission IDs for each receipt. The protected Linux writer test passed in 6.80 s. Store conformance passed in 210.599 s and required stores in 19.960 s. SQL guard exited 0. All six packages in the first race gate passed. The unavailable-origin race passed in 5.507 s. The orchestrator, queue and MCP race cases passed in 1.854 s, 1.730 s and 17.033 s respectively. The initially optimized full orchestrator test compiler exceeded its bounded memory scope. The successful compiler scope started at 9/10 GiB high/max and finished at 10500/11500 MiB. The targeted compiler flags above apply only to that package and retain race instrumentation.

The four packages in the post-refactor race check passed. Changed-package lint reported zero issues. From repository root, `python3 scripts/list-docs.py validate` validated 494 decisions and 2,258 specifications, and `git diff --check` and `git diff --cached --check` passed.

### Review verdict

Hold integration. The independent reviews of `40fb65455e...f80c28f388` found two blockers. Restart can settle a saved candidate before projecting the retained journal tail. A queued but unreserved report from a replaced incarnation can block subsequent ordinary input. The Kandev review also records retries for transient store failures and temporarily unavailable unbound writers, legacy parent protocol negotiation, stale queue cleanup and missing pre-admission unavailability reasons.

The bounded review fix rejects a predecessor's replay before consulting receipts for a replacement incarnation. The SQLite regression initially failed with a successful admission. The corrected profile and unavailable-origin cases passed under the race detector on SQLite and PostgreSQL in 10.612 s. Changed-package lint reported zero issues. The qualified provider/browser results above are from the implementation gate.

```sh
# From apps/backend, with the work order's isolated PostgreSQL fixture running
pgroot=$(cat ../../../evidence/wo02/pgroot)
flock /tmp/kandev-errands-mvp-verify.lock env GOMAXPROCS=2 GOMEMLIMIT=2GiB GOFLAGS=-p=1 go test -trimpath ./internal/errands -run '^TestErrandProfileRejectsReplayAcrossQualificationIncarnations$/SQLite' -count=1
flock /tmp/kandev-errands-mvp-verify.lock env GOMAXPROCS=2 GOMEMLIMIT=2GiB GOFLAGS=-p=1 KANDEV_TEST_POSTGRES_DSN="postgresql:///postgres?host=$pgroot/socket&port=55439" go test -trimpath -race ./internal/errands -run 'TestErrand(Profile|StartReturnsOriginalAdmission|ReturnRetiresUnavailableOrigin)' -count=1
# From the repository root
flock /tmp/kandev-errands-mvp-verify.lock env GOMAXPROCS=2 GOMEMLIMIT=2GiB GOFLAGS='-trimpath -p=1' bash scripts/lint-go-changed apps/backend/internal/errands/reserve.go apps/backend/internal/errands/profile_binding_test.go
```

### Reopened Work receipt

Local commit `e7a93e09bbd1db10658d65ec3d6990d2f12ae5dd` on `feature/recover-errands-and-h66` addresses four return findings. The two-store regression placed an obsolete report ahead of a busy successor's report and ordinary input. The first reservation committed the obsolete receipt's disposition while preserving the busy report. After a second replacement, ordinary input advanced. The dispatch regression preserved the identified submission while selecting the pending protocol for capability negotiation. Archived, replaced and deleted origins exposed `origin_unavailable` on task inspection.

From `apps/backend`, the following commands used the earlier isolated PostgreSQL fixture and the shared verification lock. The launcher in `../../../evidence/wo02/review-run` applied a user scope with 6/8 GiB memory high/max, 256 MiB swap, 200% CPU quota, GOMAXPROCS=2 and GOFLAGS=-p=1. The commit retry included -trimpath in GOFLAGS.

```sh
../../../evidence/wo02/review-run go test -trimpath ./internal/errands -run 'TestErrandReturn(DispatchUncertainty|ReplacementFIFO|RetiresUnavailableOrigin)' -count=1
../../../evidence/wo02/review-run go test -trimpath -race ./internal/errands -run 'TestErrandReturn' -count=1
../../../evidence/wo02/review-run go test -trimpath ./internal/errands -run '^TestErrandRecoveryBeforePrompt$/unknown-allocation/SQLite' -count=1
```

The first command reproduced all three regressions on both stores. The return race suite passed in 18.463 s and the implementation commit passed hooks. The third command failed at the original allocation's stop receipt after the fixture restored runtime availability. The regression remains local for the retry slice.

Integration remains on hold. The instance closes HTTP before process teardown, which can still append journal events. The ordinary retained-delivery route refuses reads for every inventoried execution, including a stopped protected handle awaiting receipt commit. The parent received the proposed attempt- and boundary-scoped replay contract. Final journal projection and the two recovery retry findings remain open.

### Protected journal and recovery retry verification

The parent approved read-only replay on the stopped attempt's retained control handle. Recovery starts at the durable SQL cursor. A terminal candidate stays attached until every sequence through the drained journal frontier is durable. The terminal transaction checks that cursor, records it in the stop receipt and creates the immutable return. The manager then releases the handle. The same allocation remains responsible across a lost create reply, a transient store error or temporary control loss.

| Review case | Failure injection and evidence |
| --- | --- |
| Candidate before the last frame | A report precedes two journal frames. Fresh SQLite and PostgreSQL services retain the first frame across missing-tail, gap, wrong-incarnation and wrong-submission reads. A healthy retry settles the original candidate with cursor 2 and a single outbox entry. |
| Executor-policy drain | Disabling Host Worktree uses the attempt owner and records the late shutdown frame and exact stop receipt. Active, recovered and unavailable owners exercise the existing policy and inventory gates. |
| Retained storage identity | A producer commits after the first teardown deadline. Missing or substituted storage at capture, a missing retained object during replay, and altered control identities all prevent positive confirmation. Recovery accepts the original journal object after its path is restored. The fixture also compacts that journal before stopping it. |
| Startup and allocation retries | A temporarily unreadable attempt record and an unavailable bound runtime recover the same stream and submission. A returning unbound allocation settles with its original boundary after either a service restart or a lost create reply. |
| Exact-origin return | Two open Chromium pages consume the compact entry and canonical report for idle and busy origins during a real Codex ACP backend restart. The worker edits once. The busy origin waits, then consumes the identified submission after an injected lost acceptance link. A second restart adds zero turns. The positive final cursor equals the count of stored output frames. |
| Replaced FIFO head and dispatch | The earlier reopened return commit retires an obsolete head, commits cleanup when a successor remains busy, exposes the unavailable-origin reason and negotiates the parent protocol while retaining submission identity. |

The focused reds reproduced a missing reattachment after a transient SQL read, a bound runtime that never recovered, an unbound runtime that returned without settling, a policy-drained attempt with zero late frames, and an accepted replacement journal file. The transient faults were removed before the final assertions.

From `apps/backend`, the following commands use the isolated PostgreSQL and bounded systemd launcher documented above. Each heavy command holds the shared verification lock.

```sh
verify=../../../evidence/wo02/review-run
bridge=/tmp/wo01-close-48qEIT1R/bridge/node_modules/.bin/codex-acp
web=/home/luancm/.kandev/tasks/make-errands-usable_esg7y61d/kandev/apps/web/dist
"$verify" go test -trimpath -count=1 ./internal/errands -run '^TestErrandRecoveryBeforePrompt$/lost-create-reply/SQLite'
"$verify" go test -trimpath -count=1 ./internal/agentctl/server/process -run '^TestErrandRecoveryStoppedJournalOwner$'
"$verify" go test -trimpath -count=1 ./internal/errands ./internal/agentctl/server/process -run 'TestErrandRecovery(BeforePrompt|StoppedJournalOwner)'
"$verify" go test -trimpath -race -count=1 ./internal/agentctl/journal
"$verify" go test -trimpath -race -count=1 ./internal/errands/... ./internal/agent/runtime/lifecycle ./internal/agentctl/server/process ./internal/agentctl/server/instance ./internal/backendapp ./internal/agentctl/server/api -run 'TestErrand|TestManagerJournalCloses|TestExecutorPolicy|TestPolicyRejects|Test.*WriterBoundary'
"$verify" env KANDEV_TEST_USER_SYSTEMD=1 KANDEV_TEST_PINNED_CODEX_ACP="$bridge" go test -trimpath -race ./internal/agentctl/server/instance -run '^TestProtectedCodexInstanceStop$' -count=1 -v
"$verify" env KANDEV_TEST_ERRAND_WEB_DIST="$web" KANDEV_ERRAND_LIVE_AGENT=codex-acp KANDEV_TEST_PINNED_CODEX_ACP="$bridge" go test -trimpath -race -v -count=1 -timeout=18m ./internal/backendapp -run '^TestErrand(RecoveryRetainedCodex|ReturnLostProviderReceipt)$'
"$verify" go test -trimpath -race ./internal/persistence/storeconformance ./internal/persistence/requiredstores -count=1
"$verify" go run -trimpath ./cmd/sqlguard ./internal
flock /tmp/kandev-errands-mvp-verify.lock systemd-run --user --scope --quiet -p MemoryHigh=10500M -p MemoryMax=11500M -p MemorySwapMax=256M -p CPUQuota=200% env GOMAXPROCS=2 GOMEMLIMIT=6GiB GOFLAGS=-p=1 go test -trimpath '-gcflags=github.com/kandev/kandev/internal/orchestrator=-N -l -c=1' -race -count=1 ./internal/orchestrator ./internal/orchestrator/messagequeue ./internal/mcp/handlers -run 'Test.*(Errand|ManagedInput|SessionAdmission|MessageTask|CheckQueueAdmissionReadiness)'
flock /tmp/kandev-errands-mvp-verify.lock systemd-run --user --scope --quiet -p MemoryHigh=10500M -p MemoryMax=11500M -p MemorySwapMax=256M -p CPUQuota=200% env GOFLAGS="-trimpath -p=1 '-gcflags=github.com/kandev/kandev/internal/orchestrator=-N -l -c=1'" GOMAXPROCS=2 GOMEMLIMIT=6GiB golangci-lint run ./internal/agent/runtime/agentctl ./internal/agent/runtime/lifecycle ./internal/agentctl/server/api ./internal/agentctl/server/instance ./internal/agentctl/server/process ./internal/agentctl/types ./internal/agentctl/journal ./internal/backendapp ./internal/errands --new-from-rev=93c6a72a1d639120817c3192624a4cc93eded058 --timeout=18m --concurrency=2
```

On `94d7649021`, the targeted retry and storage identity cases passed (16.569 s and 0.175 s). The full journal race suite passed in 17.469 s. The six-package race gate passed, including Errands on both stores in 77.442 s. The orchestrator, queue and MCP race cases passed in 1.894 s, 1.741 s and 17.812 s. The protected Linux writer stopped at 6 bytes on its original slice (events inode 808239, 6.81 s).

The final qualified Codex and Chromium runs passed for the idle origin (105.59 s, receipt `a89721dd-d527-4c5b-877f-2b8616a269c2`) and busy origin with a lost acceptance link (109.67 s, receipt `85e20eb7-1dcc-4497-b59d-defdd04c4ee9`). Exact attempt, execution, stream and submission IDs are in `../evidence/wo02/review-final-live.log`. Both runs used SQLite. Real SQLite and PostgreSQL covered the transaction and failure matrix. Store conformance and required stores passed in 220.849 s and 19.982 s. SQL guard exited 0, changed-package lint reported zero issues, and the private PostgreSQL server was stopped. From the repository root, `python3 scripts/lint-spec-files.py --all`, `python3 scripts/list-docs.py validate`, `git diff --check` and `git diff --cached --check` passed. The approved stopped-journal read contract is recorded in the owning system design.

### Second review gate

Hold integration on `feature/recover-errands-and-h66`. Fresh Standards and Spec reviews covered the cumulative diff from `40fb65455e39` to `eb70ce8afe`. Both identified a failed SQLite FULL durability check that could strand an already-admitted report. The bounded fix retains the committed mutation and origin while retrying the check, then publishes and checks readiness. Startup also waits for durability before notifying a recovered FIFO entry.

| Axis | Disposition |
| --- | --- |
| Standards and Spec | Reproduced the missed idle wake on SQLite in 4.46 s. The regression and adjacent recovery/FIFO cases passed under the race detector in 2.823 s. |
| Standards | PostgreSQL return admission and ordinary parent transcript insertion can acquire incompatible locks in opposite order. This finding comes from code inspection. A coordinated two-connection reproduction remains open. The Errands package also lacks the required goroutine leak gate. |
| Spec | Restart with a saved candidate or stop receipt can release the runtime without retiring its live executor inventory row. Unresolved attempts also expose a state without a specific recovery reason. |
| Stop receipt durability | Verified that both receipt paths call the worker transaction helper, which waits for the SQLite barrier before releasing the journal. |

From `apps/backend`, the stopped-journal owner race case passed in 1.285 s. The live Chromium/Codex and two-store results above are from the preceding implementation gate. The new fault injection specifically targets SQLite.

```sh
verify=../../../evidence/wo02/review-run
"$verify" go test -trimpath -race -count=1 ./internal/agentctl/server/process -run '^TestErrandRecoveryStoppedJournalOwner$'
"$verify" go test -trimpath ./internal/errands -run '^TestErrandReturnRetriesDurabilityBeforeNotification$/SQLite' -count=1
"$verify" go test -trimpath -race ./internal/errands -run '^TestErrandReturn(RetriesDurabilityBeforeNotification|RecoveryAfterAdmissionBeforePublication|ImmutableFIFO)$/SQLite' -count=1
# From the repository root
flock /tmp/kandev-errands-mvp-verify.lock env GOMAXPROCS=2 GOMEMLIMIT=2GiB GOFLAGS='-trimpath -p=1' bash scripts/lint-go-changed apps/backend/internal/errands/returns.go apps/backend/internal/errands/return_recovery_test.go
python3 scripts/lint-spec-files.py --all
python3 scripts/list-docs.py validate
git diff --check 40fb65455e39...HEAD
git diff --check
```

### Recovery delta after the second review

Review `f0deb4c1-60ea-4b0f-8dd9-421b8ca2ecf8` reopened four findings at `b1e4ff346f`.

- With only a saved report candidate or a committed stop receipt, a fresh manager left the persisted executor row running in both reproductions. Release now uses the durable attempt and execution to retire the exact inventory row before acknowledging release in SQL. Both cases passed against the real inventory repository.
- Unknown allocation on SQLite reproduced the missing reason on the reviewed base. Detail and summary responses expose `recovery_reason`. The bounded codes for 03b are `writer_unavailable` (restore runtime connectivity), `writer_identity_unverified` (check the original allocation), `writer_journal_unverified` (retry final journal replay), and `writer_stop_unverified` (retry the protected stop). Reattachment or settlement clears the reason.
- Two transactions in a disposable PostgreSQL schema reproduced SQLSTATE `40P01`. The ordinary writer held the conversation revision, while return admission held row locks needed by its insert. Admission now takes the active-task guard, the existing session turn advisory lock, then queue and session locks. The ordinary insertion commits and replay yields one report and one FIFO entry.
- Errands now runs `goleak.VerifyTestMain` across the package with no suppressions. Full Errands and message queue race suites passed on SQLite and PostgreSQL. The preceding qualified provider and browser receipts above cover unchanged runtime behavior.

Run the delta gates from `apps/backend` using the existing shared flock and bounded verification wrapper.

```sh
verify=../../../evidence/wo02/review-run
"$verify" go test -trimpath -race ./internal/agent/runtime/lifecycle -run '^TestErrand' -count=1
"$verify" go test -trimpath -race ./internal/errands ./internal/orchestrator/messagequeue -count=1
"$verify" go test -trimpath -race ./internal/errands -run '^TestErrandRecoveryOriginalAttempt$' -count=1
"$verify" go test -trimpath -race ./internal/errands -run '^TestErrandReturnConcurrentTranscriptInsert/PostgreSQL$' -count=3
"$verify" go test -trimpath -race ./internal/task/repository/sqlite -run '^TestPostgres(PromptIndex|ActiveTurnMetadataUpdateUsesSessionTurnLock)' -count=1
"$verify" go test -trimpath -race ./internal/persistence/storeconformance ./internal/persistence/requiredstores -count=1
"$verify" go run -trimpath ./cmd/sqlguard ./internal
"$verify" golangci-lint run ./internal/agent/runtime/lifecycle ./internal/errands ./internal/orchestrator/messagequeue ./internal/task/repository/sqlite ./internal/task/repository/turnsql --new-from-rev=b1e4ff346f --timeout=12m --concurrency=2
```

The delta review covered release and retry ordering, reason persistence and clearing, ordinary writer compatibility, and worker teardown. All listed gates passed. The PostgreSQL interleaving passed three consecutive runs. Store conformance and required stores passed on both databases, SQL guard exited zero, changed-package lint reported zero issues, and the documentation validators passed. The disposable PostgreSQL server was stopped.

### Final two-axis delta review

Reviewed `b1e4ff346f...1b9b22ebe1` on `feature/recover-errands-and-h66`. The process permission workflow reproduced a compile failure at the changed release interface. Its fixture now checks the original attempt, execution, token and boundary. A status response from a reachable peer with a missing or conflicting allocation now retains the identity-specific operator reason. The transport tests cover HTTP 404, 409, an invalid identity in a successful response and HTTP 503. The two-store tests cover the persisted reason and backfill across two consecutive opens. The coordinated PostgreSQL test now waits for the specific admission connection and shares the ordinary writer’s production lock helper.

From `apps/backend`, the shared verification wrapper bounds memory and takes the project flock. The process test failed to compile before the fixture fix. After remediation the package passed in 2.492 s and the status client cases passed in 1.069 s. The lifecycle policy race passed in 2.652 s, the focused recovery and admission races in 9.950 s, and the full two-store Errands race and leak suite in 80.509 s. The preceding live Chromium/Codex runs remain the evidence for idle and busy conversation delivery. The optional review note concerns the empty recovery reason selecting the stopping state.

```sh
verify=../../../evidence/wo02/review-run
"$verify" go test -trimpath -race ./internal/agent/runtime/lifecycle -run '^TestErrandRecoveryPolicyDrain$' -count=1
"$verify" go test -trimpath -race ./internal/errands -run '^TestErrand(RecoveryOriginalAttempt|ReturnConcurrentTranscriptInsert)$' -count=1
"$verify" go test -trimpath -race ./internal/agentctl/server/process -run '^TestErrandHostWorktreePermissionWorkflow$' -count=1
"$verify" go test -trimpath -race ./internal/agent/runtime/agentctl ./internal/agentctl/server/process -run '^Test(WriterStatusIdentityFailure|ErrandHostWorktreePermissionWorkflow)$' -count=1
"$verify" go test -trimpath -race ./internal/errands -count=1
```
