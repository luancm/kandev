---
id: "02-recovery-and-return"
title: "Recover original execution and immutable parent returns"
status: pending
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

Pending. Record exact restart/dispatch fault points, identities/digests and observed receipt states for the matrix, plus every required command and result. Do not claim once-only parent delivery from an outbox-only unit test.
