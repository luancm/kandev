---
id: "01-host-worktree"
title: "Prove Host Worktree launch, report and worker-only stop"
status: pending
wave: 1
depends_on: []
plan: "plan.md"
requirements:
  - REQ-TASKS-ERRANDS-001
  - REQ-TASKS-ERRANDS-002
  - REQ-TASKS-ERRANDS-003
  - REQ-TASKS-ERRANDS-004
  - REQ-TASKS-ERRANDS-005
  - REQ-TASKS-ERRANDS-007
acceptance_criteria:
  - AC-TASKS-ERRANDS-001.1
  - AC-TASKS-ERRANDS-001.2
  - AC-TASKS-ERRANDS-001.3
  - AC-TASKS-ERRANDS-002.1
  - AC-TASKS-ERRANDS-002.2
  - AC-TASKS-ERRANDS-002.3
  - AC-TASKS-ERRANDS-003.1
  - AC-TASKS-ERRANDS-003.2
  - AC-TASKS-ERRANDS-004.1
  - AC-TASKS-ERRANDS-005.1
  - AC-TASKS-ERRANDS-005.2
  - AC-TASKS-ERRANDS-007.1
system_design:
  - ../../specs/tasks/system-design/errands.md
---

# Task 01: Host Worktree launch, report and worker-only stop

## Summary

Prove the independent owner through authenticated start/get/cancel with real SQL and an actual tool-running Host Worktree worker. This is the design feasibility gate: leave the parent and sibling usable in their existing dirty checkout and report actual evidence before proceeding to Task 02.

## In scope

- Add errand/attempt/event/return records, retry fingerprint and basic service-owned launch/return loops, schema registration/conformance, parent MCP tools and worker completion capability. Start returns after durable admission; disconnecting its caller does not cancel accepted work.
- Add typed runtime owner and owner-attempt launch, inventory, journal and execution keys; owner-aware durable output adapter and common-event routing. Preserve the ordinary task and Office paths.
- Extract generation-fenced attach-only resolution; register the attempt under task cleanup admission before allocation; wire task archive/delete/transfer fences. No repository preparation and no worker task-session row.
- Structured success/blocked/failure reports, terminal-intent arbitration, exact standalone worker stop and positive writer-stop evidence. Use immutable outbox and internal managed-input return for the basic busy/idle origin cases.
- Extend mock-agent tool/writer fixtures and backend composition tests to exercise the public MCP seam. Tests listed here are new additions; nearby Office reconciliation and environment reuse tests supply patterns.
- Qualify one concrete configured Codex ACP profile through the same Host Worktree seam before opening the gate. Use isolated disposable task data and fixture files; record actual profile, model, bridge/transport version, platform, journal/submission support and contained writer-stop evidence. Do not run against a developer's main instance.

## Out of scope

Full restart/delivery fault matrix, polished UI, additional executors, performance benchmark claims, automatic retries of edits, task/session creation for workers, prototype imports, or a parallel runtime framework.

## Acceptance

1. `TestErrandHostWorktree` starts a worker from an authenticated real parent with pre-existing dirty/untracked files and a live sibling, observes the assigned edit/output, and receives exactly one evidenced report in the initiating session. Hold readiness: start must return an inspectable/cancellable ID before readiness; retry a lost response without another editor. Foreign/sibling authority is rejected; a permission blocker returns partial evidence without its protected action. `TestErrandHostWorktreeProvider` repeats edit/report/stop with a concrete Codex ACP profile; mock-only evidence does not pass this gate.
2. `TestErrandOutputIsolation` and `TestErrandJournalOwner` prove zero new worker `task_sessions`, zero ordinary worker tool/text projections, summary rebuilds and tab updates, and distinct launch/journal/cursor/submission identities for two workers on the same environment. The errand adapter must pass real durable SQL admission without a fabricated task session.
3. A second worker and its background writer stop during editing before cancelled is reported. Parent/sibling writers keep progressing and dirty files remain byte-preserved except assigned edits; missing-runtime/turn-end alone remains unconfirmed. A barrier around allocation races cancel/archive/generation change and proves no late prompt or environment release with an unresolved worker.

## Verification

Run a narrow named case per red/green step without race. At the completed slice, run the following from repo root; PostgreSQL must use a disposable test database, and absence of that prerequisite is a pending gate, not a pass.

```bash
(cd apps/backend && go test -trimpath -race ./internal/backendapp ./internal/errands/... -run 'TestErrand(HostWorktree|OutputIsolation|JournalOwner|AttachmentFence|Authorization)' -count=1)
(cd apps/backend && KANDEV_ERRAND_LIVE_AGENT=codex-acp go test -trimpath -race ./internal/backendapp -run '^TestErrandHostWorktreeProvider$' -count=1 -v)
(cd apps/backend && go test -trimpath -race ./internal/agent/runtime/lifecycle ./internal/orchestrator/executor ./internal/orchestrator/messagequeue -run 'Test.*(Errand|RunSession|RunOwner|ManagedInput|WorkspaceReuse)' -count=1)
(cd apps/backend && go run -trimpath ./cmd/sqlguard ./internal)
(cd apps/backend && go test -trimpath -race ./internal/persistence/storeconformance -count=1)
(cd apps/backend && KANDEV_TEST_POSTGRES_DSN="${KANDEV_TEST_POSTGRES_DSN:?set an isolated PostgreSQL test DSN}" go test -trimpath -race ./internal/errands/... ./internal/persistence/storeconformance -count=1)
git diff --check
```

Before the slice gate, format the explicit changed Go paths with gofmt, then run `bash scripts/lint-go-changed <explicit changed Go paths>` once. The placeholder denotes the actual scoped path list recorded in Results; do not lint the entire backend during the inner loop. Do not build production binaries between individual TDD steps; the real worker fixture can build the required standalone/mock helper once for this proof.

The live-provider command opts into actual model/tool use on disposable fixtures and must fail rather than skip when profile/auth/capability prerequisites are missing. Resolve a compatible configured concrete profile from the runtime catalog and pin it in the evidence receipt; the current catalog offers `codex-acp` profiles. It does not authorize creating persistent Kandev tasks/sessions or testing the operator's main instance. Missing credentials or proof leaves Task 01 pending and Tasks 02-04 blocked.

## Files likely touched

- New `apps/backend/internal/errands/{service.go,models.go,repository/sqlite/}` and backend composition `errands*.go`, `errands_host_worktree_test.go`.
- `apps/backend/internal/mcp/{handlers,tools,profile}/` for parent/worker principals and tool registration; discover exact registration files before editing.
- `apps/backend/internal/agent/runtime/{facade.go,lifecycle/types.go,lifecycle/manager_launch.go,lifecycle/execution_store.go,lifecycle/events.go,lifecycle/run_owner_persistence.go,lifecycle/durable_delivery_stream.go,lifecycle/manager_interaction.go}`.
- `apps/backend/internal/orchestrator/executor/{executor_environment_reuse.go,executor_execute.go}`, task cleanup/ownership-transfer service and owner-specific lifecycle routing.
- `apps/backend/internal/orchestrator/messagequeue/{managed_inputs.go,managed_inputs_sqlite.go,managed_inputs_memory.go}` and internal return adapter.
- `apps/backend/internal/persistence/{requiredstores,storeconformance}`, `apps/backend/cmd/mock-agent/`, agentctl exact-stop seam only if required for evidence.

## Dependencies and inputs

None. Read the paired design sections Current-source reconciliation through Parent return, the proposed ADR, backend/scoped agentctl instructions, lifecycle evidence checklist, and existing Office/environment reuse tests. Re-fetch canonical upstream and record current HEAD/base before editing; revalidate changed contracts if it moved. Never read a prototype implementation as a source to copy.

## Risks

The task SQL projector's task-session join, shared-environment journal fallback, or cleanup registration race may invalidate naive reuse. If positive independent-owner attachment/output/stop cannot be proved, record the exact dependency and stop at the design gate; do not insert a hidden session or stop the shared environment to make the tests pass.

## Parallelism

`sequential`

## Results

Pending. Record the public start/get/cancel receipts, exact base/head, worker and sibling identities, touched paths, zero-projection counters, positive stop evidence and continuing sibling writes. Map pause/stop, ownership transfer, duplicate starts and concurrent workers to their ACs; restart and lost-return scenarios belong to Task 02. No Task 02 execution until this gate passes.
