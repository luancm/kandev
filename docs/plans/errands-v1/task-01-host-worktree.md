---
id: "01-host-worktree"
title: "Prove Host Worktree launch, report and worker-only stop"
status: implemented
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

Prove the independent owner through authenticated start/get/cancel with real SQL and an actual tool-running Host Worktree worker. The first Linux probe at `41947b8ec3` found a writer outside the bridge process group. This work order owns the containment qualification and the full public proof. 03a follows acceptance and integration of 01.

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
3. Cancel a second worker during an edit. Confirm its background writer belongs to the attempt's cgroup even when its process group differs from the bridge's. A durable stop receipt for the empty, fenced subtree precedes terminal cancellation and checkout release. Parent and sibling writers outside that subtree keep progressing, and unrelated dirty bytes survive. Race allocation against cancel, archive and generation change. An unresolved writer keeps the attachment and prevents a late prompt.

## Linux qualification

1. **Establish the host capability.** Use a disposable Linux Host Worktree installation, real SQL, the candidate standalone agentctl and the concrete Codex ACP profile. Qualify a dedicated systemd worker service in a retained per-attempt cgroup v2 slice. Verify placement from birth, service-only stop, recursive population observation and closure of worker admission. Record which control files and service-management endpoints the worker's effective sandbox permits, and how each enabled writing tool enters the domain. Capture the host, kernel, profile, sandbox and tool configuration. In `TestErrandHostWorktree`, use unavailable service placement, worker access to service management and an unaccounted external tool as admission cases. Each must return a visible failure with zero worker starts. The disposable service probe succeeded while the operator's shared service reported `Delegate=no`.
2. **Prove the lifecycle boundary.** In `TestErrandAttemptContainment`, cover a cancel during allocation, a repeated stop after an acknowledgment is lost, and a stale or foreign allocation token. Inject missing or replaced handle evidence and a stop timeout. Check that the successor stays live and an uncertain stop retains its attachment. Adapt the child branch's standalone test to assert that the legacy group descriptor leaves the observed writer unconfirmed. Keep the failed observation at `41947b8ec3` in Results. The public provider test supplies positive evidence against the [Linux stop contract](../../specs/tasks/system-design/errands.md#linux-host-worktree-stop-proof).
3. **Prove the public outcome.** Use ordinary worker tools to edit an assigned file and return one report. On the separate cancellation run, watch a real background writer make progress before Cancel. Record membership of the writer, continued writes by the parent and sibling across cancellation, the final writer byte count and the exact durable stop receipt. Compare the unrelated tracked and untracked bytes against their original contents. Record one canonical report and admission receipt at the initiating session for the successful attempt, plus the zero worker-session and ordinary-projection counts. Missing host capability, provider credentials or real SQL leaves the gate blocked.

## Verification

Run a narrow named case per red/green step without race. At the completed slice, run the following from repo root; PostgreSQL must use a disposable test database, and absence of that prerequisite is a pending gate, not a pass.

```bash
(cd apps/backend && go test -trimpath -race ./internal/agentctl/server/instance -run '^TestErrandAttemptContainment$' -count=1 -v)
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
- `apps/backend/internal/persistence/{requiredstores,storeconformance}`, `apps/backend/cmd/mock-agent/`.
- `apps/backend/internal/agentctl/server/{instance,process}/`, the authenticated delivery descriptor and `apps/backend/internal/agent/runtime/lifecycle/executor_standalone.go` for attempt-scoped placement, stop and receipt acknowledgment.

## Dependencies and inputs

None. Read the paired design sections Current-source reconciliation through Parent return, the Linux containment ADR, backend/scoped agentctl instructions, lifecycle evidence checklist, and existing Office/environment reuse tests. Re-fetch canonical upstream and record current HEAD/base before editing; revalidate changed contracts if it moved. Never read a prototype implementation as a source to copy.

## Risks

The task SQL projector's task-session join, shared-environment journal fallback, or cleanup registration race may invalidate naive reuse. If positive independent-owner attachment/output/stop cannot be proved, record the exact dependency and stop at the design gate; do not insert a hidden session or stop the shared environment to make the tests pass.

## Parallelism

`sequential`

## Results

**Public Host Worktree proof, 2026-12-10.** Branch `feature/prove-errands-on-a-d-y9s` used the accepted single-user trust assumption. The shared runtime stop implementation is `a6068a97d0`. The real Linux x86-64 Codex ACP 2.12.1 profile used bundled Codex CLI 0.172.0 and `gpt-6.1-sol`. A disposable backend, ordinary authenticated parent and sibling sessions, a dirty shared checkout and real SQLite exercised public start, get, cancel and the restricted worker report tool. The test driver selected the provider profile and created fixture files. Product code performed allocation, admission, checkout attachment, tool execution, report delivery and verified stop.

The assigned edit wrote the exact bytes `proof complete\n` to `assigned.txt`. Errand `b28b3647-02e2-410b-be76-c17c72f6eeef` delivered one canonical report `bcbd8a38-7d6a-458e-bbad-fa2be13f21ea` and one admission receipt `0f705ce6-2a1f-4875-9f37-2777393e942e` to parent session `c202ab37-691c-468d-b7cb-8cf09d82e189`, incarnation `df530dcb-c25e-4d5a-9f37-3abda901e93e`. SQL retained exactly two ordinary sessions, zero worker sessions or ordinary worker projections, and 45 private frames for the successful worker.

In the separate cancellation, the worker, parent and sibling advanced from 570/116/708 to 576/122/714 bytes. Real parent cancellation of `c06b6026-891b-44a0-8a8f-a94d2497a979` closed admission and drained starts. The writer's open descriptor mapped to the retained slice (directory inode 704721). Its original events descriptor (inode 704727) reported an empty subtree. File sizes at verified stop were 660/208/800, then 660/224/816 two seconds later. The assigned worker stopped and both controls continued. Tracked and untracked dirty bytes retained their digests. A preliminary detached parent control produced no bytes and was discarded before measuring this arm.

A fresh backend process reopened the same database. Both stop receipts, canonical message IDs and exact-origin admission IDs matched their pre-restart values. The resumed original parent retrieved both terminal states. Queue admission is the delivery observation here. The sanitized snapshots and writer observations remain in the task workspace at `../evidence/wo01-single-user-20261210/{before-restart.json,after-restart.json,cancel-proof.json}`. The command below builds the two disposable binaries and exercises the public workflow again using the real logged-in provider.

```sh
cd apps/backend
systemd-run --user --scope --quiet -p MemoryHigh=3G -p MemoryMax=4G -p MemorySwapMax=256M -p CPUQuota=150% \
  env GOMAXPROCS=2 GOMEMLIMIT=1GiB GOFLAGS=-p=1 KANDEV_ERRAND_LIVE_AGENT=codex-acp \
  KANDEV_TEST_PINNED_CODEX_ACP=/tmp/wo01-close-48qEIT1R/bridge/node_modules/.bin/codex-acp \
  go test -trimpath -race -count=1 -timeout=15m -v ./internal/backendapp -run '^TestErrandHostWorktreeProvider$'
```

**Review receipt.** Runtime and public workflow commit `2ef2e986d76ee5133245fff384163e26d139a8e2` builds on shared protected-stop commit `a6068a97d0`. The repeatable race-enabled provider test above passed in 351.86 seconds. Worker/parent/sibling bytes were 162/128/330 at stop and 162/144/346 two seconds later. The restarted disposable backend read both exact receipts, and the original parent retrieved succeeded and cancelled. See `../evidence/wo01-single-user-20261210/repeatable-provider.log` for IDs. Earlier test-driver trials exposed startup and control-turn timing assumptions. The final driver waits for readiness and the ordinary control turns to finish before restarting.

The following checks passed from `apps/backend`. The PostgreSQL wrapper set the DSN for the disposable PostgreSQL 16 socket only. Store conformance took 348.22 seconds. The scoped commit hook ran gofmt, architecture checks and changed-package Go lint successfully. `git diff --cached --check` passed. The host OOM-restarted the operator service during an earlier overlapping verification run. The repeatable proof and final checks used serialized resource-capped scopes and the service remained active.

```sh
/tmp/wo01-pg-fZfTP063/test go test -trimpath -race ./internal/errands/... ./internal/persistence/storeconformance -count=1
go run -trimpath ./cmd/sqlguard ./internal
go test -trimpath -race ./internal/agent/runtime/lifecycle ./internal/orchestrator/executor ./internal/orchestrator/messagequeue -run 'Test.*(Errand|RunSession|RunOwner|ManagedInput|WorkspaceReuse)' -count=1
KANDEV_TEST_USER_SYSTEMD=1 KANDEV_TEST_PINNED_CODEX_ACP=/tmp/wo01-close-48qEIT1R/bridge/node_modules/.bin/codex-acp go test -trimpath -race -count=1 ./internal/agentctl/server/workerdomain ./internal/agentctl/server/instance ./internal/agentctl/server/process ./internal/task/service -run 'Test.*(Protected|Errand|ArchiveReclaimPreserves|DeleteTaskTreeStop)'
```

**Blocked on Linux writer containment, 2026-12-03.** Keep orders 02–04 on hold and the ownership ADR proposed. The standalone stop call succeeded in the provider probe. Its durable process identity covered the bridge's group, while the tool writer ran in a separate OS session and group. The approved stop contract requires an out-of-group writer to leave cancellation unconfirmed.

The clean dedicated branch `feature/prove-errands-on-a-d-y9s` matched the parent at `77f572ab9f307c3b28bca46af67d8d7bb902c045`. `git merge-base --is-ancestor 68573ca360 HEAD` passed. `git fetch --no-tags upstream main` and `git merge-base HEAD upstream/main` confirmed canonical base `b581c31ac5704552f80f7d189e5fff72d3b32e9b`. Order 01 has no preceding implementation order.

**Contracts on this base.** Lifecycle coalesces launches by task session. With an empty session, the executor request uses the environment for its journal. The executor checks retired environments and canonical repository rows in `validateReuseEnvironmentInventoryWithIdentity`. The ordinary durable SQL projector joins task sessions. Managed-input admission fingerprints an occurrence against the exact task, session and incarnation, then inserts the queue item and receipt in one transaction. These seams still require owner-aware admission, attachment and return work.

**Partial implementation.** Two typed worker attempts sharing an environment now receive separate journal and inventory keys at executor request creation. The initial focused test failed on an empty inventory identity. Its passing successor checks both executor request fields and the bound inventory key. The focused race run also passed for the existing Office registration and task-session journal cases. This is a prerequisite for AC-TASKS-ERRANDS-002.3. SQL output projection and public admission remain pending.

**Provider evidence for AC-TASKS-ERRANDS-005.1.** On Linux x86_64, an isolated standalone instance launched `@agentclientprotocol/codex-acp` 2.12.1, bundled `codex-cli` 0.172.0, using ACP stdio and model `gpt-6.1-sol`. The real agent ran `sh fixture.sh & wait` in a temporary directory. The fixture held its output file open while writing. The test identified that shell through its open descriptor under host `/proc`, sampled the live delivery descriptor, checked the prompt was still active and stopped the exact instance.

- Instance `c24d155e-e8ca-4f07-94d5-6f9e89986712`, native session `01a23972-693f-7060-9fad-0f908beeba35`. Recorded agent PID/PGID `3533173`, SID `3532818`. Writer PID `3534483`, PGID/SID `3534460`.
- `StopInstance` returned nil. The writer PID disappeared and its fixture had 10 bytes at stop. The live test exited 1 on group coverage. An earlier instrumented run observed the intervening Codex sandbox processes and the same separation. The fixture itself performs no session or group changes.
- The Linux delivery descriptor exposes the bridge process identity. Linux agentctl teardown checks that process group. Observing this particular writer exit from the test cannot establish production evidence for every provider-owned writer. An independent containment or provider job proof needs a design decision before work resumes.

**Reproduction and checks.** From the repository root, the provider command below requires the real bridge on PATH and valid credentials. The recorded run installed the pinned bridge in a temporary npm prefix because the existing PATH supplied version 2.7.0. For a fresh run, replace the temporary root in both commands with an empty disposable directory. No installed Errands implementation participated.

```bash
mkdir -p /tmp/kandev-order01-jjj7c7ck/bridge
(cd /tmp/kandev-order01-jjj7c7ck/bridge && env -u npm_config_allow_scripts NPM_CONFIG_USERCONFIG=/dev/null npm install --ignore-scripts --no-audit --no-fund @agentclientprotocol/codex-acp@2.12.1)
(cd apps/backend && go test -trimpath ./internal/agent/runtime/lifecycle -run '^TestErrandJournalOwner$' -count=1)
(cd apps/backend && PATH="/tmp/kandev-order01-jjj7c7ck/bridge/node_modules/.bin:$PATH" KANDEV_ERRAND_LIVE_AGENT=codex-acp go test -trimpath ./internal/agentctl/server/instance -run '^TestErrandCodexWriterContainment$' -count=1 -v)
(cd apps/backend && go test -trimpath -race ./internal/agent/runtime/lifecycle -run '^Test(ErrandJournalOwner|RunOwnerRegistrationPersistsWithoutTaskSession|PrepareExecutionCreateRequestRetainsSessionJournalOwnership)$' -count=1)
bash scripts/lint-go-changed apps/backend/internal/agent/runtime/lifecycle/errand_owner_test.go apps/backend/internal/agent/runtime/lifecycle/manager_launch.go apps/backend/internal/agent/runtime/lifecycle/run_owner_persistence.go apps/backend/internal/agent/runtime/lifecycle/types.go apps/backend/internal/agentctl/server/instance/errand_writer_linux_test.go
git diff --check
```

The journal test passed, the containment assertion failed as recorded, and the three-case race run passed. Changed-package lint timed out while loading packages alongside the cold race build. Repeating the same lint command with `GOMAXPROCS=4 GOMEMLIMIT=4GiB` after the build passed. `git diff --check` passed.

**Unqualified.** The probe used standalone agentctl and a temporary directory. The public Host Worktree fixture, configured profile selection, dirty-byte preservation with live parent/sibling progress, identified submission and isolated SQL projection, canonical report and admission receipt, zero ordinary projections, authorization, duplicate start, late allocation, ownership transfer and store conformance all remain open. No worker support claim or workflow advance follows from the probe.

**December 9 qualification and admission.** On branch `feature/prove-errands-on-a-d-y9s` at base `41947b8ec3`, an attempt-private, read-only Codex managed configuration disabled external MCP and constrained browser, computer and plugin tools. Codex ACP 2.12.1, CLI 0.172.0 and `gpt-6.1-sol` confirmed workspace-write mode. The local code-mode host had to remain enabled for this model to edit. The live tool's inventory returned 11 nested tools. Separate ordinary `apply_patch` and `write_stdin` probes changed their worker-private backing files while the respective outside fixtures retained their sentinels. An ordinary shell writer with a distinct PGID remained inside its worker service. Stopping only that service took 42 ms. The same active slice and events inode reported empty, worker ticks remained at 10, both outside fixture counts advanced from 65 to 75, and the dirty binary hash matched. These controls were shell processes. Public parent and sibling TaskSession acceptance remains open.

**Production blocker.** The standalone ACP client omits host file and terminal capabilities from negotiation, but its registered receiver implements host writes and terminal creation outside the proposed worker slice. The supported Codex managed-tool gate rejects the concrete adapter. The provider-side policy and the tested native tools do not bind or restrict these agentctl handlers. Production admission needs an errand-bound receive policy, the verified private unit policy, and a scoped reporting route. The public gate remains closed and an allocated attempt without complete stop evidence remains unconfirmed. The task workspace retained the full commands, policy files, counts and mount witnesses at `../evidence/wo01-profile-20261209/result.md` relative to the dedicated checkout.

**Fail-closed lifecycle regression.** The new launch test initially failed because lifecycle returned success for an unqualified errand. Admission now rejects that owner before executor allocation, including when a permissive owner callback is supplied. Under the same fixture the ordinary task control reaches allocation. SQL attempt ownership, attachment and retry fencing, public original-session report/receipt and restart recovery remain open. No qualification status or successor release follows from this regression.

```bash
(cd apps/backend && go test -trimpath ./internal/agent/runtime/lifecycle -run '^TestErrandLaunchRequiresWriterContainment$' -count=1 -v)
(cd apps/backend && GOMAXPROCS=4 go test -trimpath -race ./internal/agent/runtime/lifecycle -run '^Test(ErrandLaunchRequiresWriterContainment|ErrandJournalOwner|RunOwnerLaunchCreatesWorkspaceWithoutTaskMarker|RunOwnerRegistrationPersistsWithoutTaskSession|PrepareExecutionCreateRequestRetainsSessionJournalOwnership)$' -count=1 -v)
GOMAXPROCS=4 GOMEMLIMIT=4GiB bash scripts/lint-go-changed apps/backend/internal/agent/runtime/lifecycle/errand_owner_test.go apps/backend/internal/agent/runtime/lifecycle/manager_launch.go
git diff --check
```

The focused regression passed after the change. All five named race cases passed, changed-file lint reported zero issues, and the diff check passed.

### Allocation-bound receiver and report transport, December 9

On `feature/prove-errands-on-a-d-y9s`, commit `5717151313` threads the allocation through standalone instance creation, selects the ACP v1 worker receiver and denies host filesystem and terminal operations. The receiver regression first observed a successful host fixture read by the restricted receiver. The lifecycle regression first observed an absent allocation binding, and the instance policy regression first observed ACP v2 selection. All three passed after implementation. The ordinary client still read the fixture.

The next API regression initially returned the two ordinary Kandev endpoints. The API was injecting them after process-level filtering. A bound worker now advertises one completion registry with an attempt-specific bearer. A different attempt's bearer is rejected. The backend stream is restricted to that action and its initial submission. The stream regression initially dispatched an ordinary task action, then a later submission, before the corresponding checks were implemented.

A separate real-provider experiment used the pinned ACP bridge 2.12.1, bundled CLI 0.172.0 and `gpt-6.1-sol[low]` in a temporary protected service with a read-only managed policy authorizing one reporting URL. Its data-only fixture received one authenticated initialize, tools/list and tools/call, with the expected report and no permission prompt. The provider selected workspace agent mode. Both owned units were inactive after cleanup. Two earlier runs stopped at unnecessary legacy model selection. The successful run checked the provider's effective model option. The fixture did not implement SQL admission or parent return.

Commands from the checkout root:

```bash
(cd apps/backend && go test -trimpath ./internal/agent/runtime/lifecycle ./internal/agentctl/server/process ./internal/agentctl/server/adapter/transport/acp -run '^Test(ErrandJournalOwner|ErrandReceiverDeniesHostTools|ErrandInstancePolicy)$' -count=1)
(cd apps/backend && go test -trimpath -race ./internal/agent/runtime/lifecycle ./internal/agentctl/server/process ./internal/agentctl/server/adapter/transport/acp ./internal/agentctl/server/instance ./internal/agentctl/server/config ./internal/agent/runtime/agentctl -run 'Test.*(Errand|InstanceOverrides|ACPV2|ManagedToolPolicy)' -count=1)
(cd apps/backend && go test -trimpath ./internal/agentctl/server/api -run '^TestErrandReportSurface$' -count=1)
(cd apps/backend && go test -trimpath ./internal/agent/runtime/lifecycle -run '^TestErrandStreamToolPolicy$' -count=1)
(cd apps/backend && go test -trimpath -race ./internal/agent/runtime/lifecycle ./internal/agentctl/server/api ./internal/agentctl/server/process ./internal/mcp/scope -run 'Test.*(Errand|MCPHandlerFor|SessionMCPServers|MCPRoutesPreserve)' -count=1)
git ls-files -m -o --exclude-standard -- apps/backend | xargs -r env GOMAXPROCS=4 GOMEMLIMIT=4GiB bash scripts/lint-go-changed
python3 ../evidence/wo01-report-20261209/provider_report.py
git diff --check
```

The live provider receipt is in `../evidence/wo01-report-20261209/provider-c1fe52e71d04195b0d3c6bcc.json`. The protected service launch in that receipt is test instrumentation. Public qualification remains pending and the four successors stay held.


**Control authority review.** The report-channel commit is `8134725142`. The user manager accepted ordinary disposable-unit operations issued by this Kandev task and, independently, by the parent task. Worker-only sandbox restrictions isolate the qualified worker from that manager. The published observations do not establish that agentctl alone has placement authority relative to ordinary same-account host sessions. The parent has the scope decision for the proposed ADR. If those sessions are outside the trust boundary, the host needs an independently enforced management principal. Public admission stays closed pending disposition. See `../evidence/wo01-report-20261209/result.md` for the tested alternatives, host observations and verification boundary.

### Independent SQL owner and exact-origin return, December 9

Implementation commit `409d0937d5` on `feature/prove-errands-on-a-d-y9s` adds the SQL attempt, attachment, event and return owner, authenticated parent get/cancel and submission-bound report ingestion. The lifecycle gate still denies public launch. The parent confirmed that ordinary sessions on this shared account remain outside the management trust boundary.

The deterministic integration tests used the production repositories, MCP dispatcher, admission transaction and a disposable SQLite database or PostgreSQL 16.16 schema. The two task-session rows, principals, output and stop observations came from fixtures. Concurrent reservations returned one attempt. Reusing the request ID with different content conflicted. An active attachment prevented a generation change. A late allocation after cancellation could bind its precise identity, but its prompt could not start. SQL rejected reuse of a slice invocation by another attempt. Replaying a frame with different bytes, a sibling's cancellation, a foreign report submission and a changed stop receipt were all rejected.

For a successful fixture report each engine had one canonical message at `task/parent/inc-parent`, one identified managed-input receipt and its corresponding queue admission. Each retained its two original task-session rows and had zero ordinary worker messages. A forced transcript-ID collision rolled the entire admission back. Replaying after a successful admission preserved the IDs. A separate process committed a fixture cancellation receipt and exited. Its successor read it from the database, accepted an exact replay and rejected a different events inode. A fresh return worker also resumed a pending return and notified its exact origin.

| Database | Errand | Canonical parent message | Managed-input receipt |
| --- | --- | --- | --- |
| SQLite | `d3f52800-9830-4aed-8212-205af5d5b90e` | `a8774df2-1be0-44c7-8925-8ef4a01f5c92` | `bb707a70-bbe5-4a43-96bd-85aafd640ac3` |
| PostgreSQL | `c0977f2e-56cb-401c-a008-3bb8b831501f` | `e802a0e2-9b98-4081-8310-ba85bcea5ba3` | `8079470a-aadd-464c-b7d2-7142783440f9` |

The commands below ran from the checkout root. The fixture wrapper sets `KANDEV_TEST_POSTGRES_DSN` to a private Unix socket in its own directory. Each PostgreSQL test creates an isolated schema. The tests, backend build, SQL guard, Go lint and diff checks passed. The full adjacent MCP run initially exposed two obsolete tool counts. After updating them to include get/cancel and checking that start remains absent, the full server suite passed. Sanitized fixture evidence is in `../evidence/wo01-sql-20261209/sql-fixtures.txt` relative to the dedicated checkout.

```bash
pgfixture=$(cat /tmp/wo01-pg-ff68.path)
(cd apps/backend && "$pgfixture/test" go test -trimpath -race ./internal/errands/... ./internal/backendapp ./internal/agent/runtime/lifecycle ./internal/orchestrator/executor ./internal/orchestrator/messagequeue -run 'Test.*(Errand|RunSession|RunOwner|ManagedInput|WorkspaceReuse|RequiredStore|RegisterMCP)' -count=1 -v)
(cd apps/backend && "$pgfixture/test" go test -trimpath -race ./internal/persistence/storeconformance ./internal/persistence/requiredstores -count=1)
(cd apps/backend && "$pgfixture/test" go test -trimpath -race ./internal/persistence/storeconformance -run '^TestStoreConformance$/.*/errands' -count=1 -v)
(cd apps/backend && "$pgfixture/test" go test -trimpath -race ./internal/mcp/handlers ./internal/mcp/profile ./internal/mcp/server ./internal/orchestrator/messagequeue -count=1)
(cd apps/backend && "$pgfixture/test" go test -trimpath -race ./internal/mcp/server -count=1)
(cd apps/backend && "$pgfixture/test" go test -trimpath -race ./internal/backendapp -run 'Test.*(RequiredStore|RegisterMCP|OrchestratorAndAutomationConsumers)' -count=1)
(cd apps/backend && go run -trimpath ./cmd/sqlguard ./internal)
(cd apps/backend && go build -trimpath -tags fts5 -o "$pgfixture/kandev" ./cmd/kandev)
git diff --cached --name-only -- '*.go' | xargs -r env GOMAXPROCS=4 GOMEMLIMIT=4GiB bash scripts/lint-go-changed
git diff --cached --check
git diff --check
LD_LIBRARY_PATH="$pgfixture/image/usr/lib/x86_64-linux-gnu" "$pgfixture/image/usr/lib/postgresql/16/bin/pg_ctl" -D "$pgfixture/data" -m fast -w stop
```

**Public gate held.** Production qualification still requires a disposable installation with manager authority exclusive to agentctl, protected placement of every enabled writer, and an authenticated exact-instance stop with closed placement, drained launch and an empty retained slice. The public start, dirty shared-checkout edit/report, and mid-edit writer cancellation with live parent and sibling progress still need end-to-end proof on that installation. The SQL fixtures establish persistence and admission behavior. They supply no live process-containment evidence. Order 01 remains in Work, the ADR remains proposed, and the four successors remain held.

### Worker stream admission and permission evidence, December 9

Commit `22bf8b2fa9` on `feature/prove-errands-on-a-d-y9s` connects the runtime event receiver to the SQL attempt store. Reconnect reads the committed attempt cursor and checks it against the peer's stream descriptor and retained range. A permission request commits a blocked intent and the frame supplying its evidence in one transaction. The attempt stays in `stopping` until the owner supplies a matching positive stop receipt.

`TestErrandFrameCommitAndReplay` used SQLite, a fixture-reserved attempt and an HTTP test peer. It retained sequences 1 and 2, accepted identical replay, rejected a gap and a foreign submission, and observed sequence 2 acknowledged at the peer. The single pre-existing task session remained. The ordinary inbox, transcript and errand return table each contained zero rows. The regression initially left the permission request in `running`. The real Codex profile and live parent/sibling were not involved in this test.

The following commands passed from the checkout root. The private PostgreSQL 16.16 fixture served the cross-database errand tests and was stopped after verification.

```bash
pgfixture=$(cat /tmp/wo01-pg-ff68.path)
(cd apps/backend && go test -trimpath ./internal/agent/runtime/lifecycle ./internal/errands -run 'TestErrand(FrameCommitAndReplay|AuthenticatedDispatch)$' -count=1)
(cd apps/backend && "$pgfixture/test" go test -trimpath -race ./internal/agent/runtime/lifecycle ./internal/errands ./internal/backendapp -run 'Test.*(Errand|DeliveryPreflight|DurableDeliveryAck|RecoveryReplay|RequiredStoreBootstrapCompleteness)' -count=1)
(cd apps/backend && go run -trimpath ./cmd/sqlguard ./internal && go build -trimpath -tags fts5 -o "$pgfixture/kandev" ./cmd/kandev)
git diff --cached --name-only -- '*.go' | xargs -r env GOMAXPROCS=4 GOMEMLIMIT=4GiB bash scripts/lint-go-changed
git diff --cached --check
git diff --check
LD_LIBRARY_PATH="$pgfixture/image/usr/lib/x86_64-linux-gnu" "$pgfixture/image/usr/lib/postgresql/16/bin/pg_ctl" -D "$pgfixture/data" -m fast -w stop
```

The outstanding qualification needs a disposable Linux installation where agentctl alone controls placement and stop for this worker. The parent owns that prerequisite. Remaining work includes the protected public start and exact stop integration, cleanup fencing against that owner, and both live dirty-checkout runs. The shared-account host still rejects public worker launch.

### Two-axis review of the public workflow, December 10

Reviewed the cumulative `77f572ab9f...d01475dff6` change on `feature/prove-errands-on-a-d-y9s`. The current parent branch already included the reviewed head. Both reviewers found the cancellation window after the SQL allocation claim and before the first runtime call. A dispatcher that knows it never called the allocator can now settle that attempt with a no-allocation receipt. A typed rejection before instance creation supplies the same evidence. Ambiguous creation still retains the attachment.

The other review corrections accept journal-sized worker frames, require evidence for a successful worker report, and bind pending permission interactions to the worker allocation lifetime. The deterministic SQLite public-dispatch test uses a mock ACP peer connected to the agentctl permission handler. The peer reads the dirty sentinel and requests permission to replace it. The blocked report references the durable request frame, including the observed byte count and requested edit. The original turn and queue incarnation receive one canonical report and admission receipt. Process teardown drains the interaction, late approval fails and the original bytes survive. The allocator and its boundary receipt are fixtures in this test. The separate real provider runs establish Linux writer containment.

Three focused SQLite regressions initially failed on the reviewed code. The cancellation did not settle, a 70 KiB frame was rejected, and an evidence-free success was accepted. The first permission fixture using production teardown timed out waiting for the blocked return. The same fixture passed after binding the permission callback to instance admission. The public workflow, adjacent permission cases, authentication, retries, stream isolation and stop regressions passed the following serialized commands. The private PostgreSQL server used a Unix socket and was stopped after verification.

```sh
# From the repository root
git status --short --branch
git merge-base --is-ancestor 68573ca360 HEAD
git merge-base --is-ancestor 77f572ab9f HEAD
git diff --check 77f572ab9f...d01475dff6
git diff --cached --check
git diff --cached --name-only -- '*.go' | xargs -r gofmt -l

cd apps/backend
env GOMAXPROCS=2 GOMEMLIMIT=1GiB GOFLAGS=-p=1 go test -trimpath ./internal/errands -run 'TestErrand(CancelBeforeAllocationCall|TurnWithoutReportRequiresStop|AuthenticatedDispatch)$' -count=1
env GOMAXPROCS=2 GOMEMLIMIT=1GiB GOFLAGS=-p=1 go test -trimpath ./internal/agentctl/server/process -run '^TestErrandHostWorktreePermissionWorkflow$' -count=1 -timeout=40s
systemd-run --user --scope --quiet -p MemoryHigh=3G -p MemoryMax=4G -p MemorySwapMax=256M -p CPUQuota=150% env GOMAXPROCS=2 GOMEMLIMIT=1GiB GOFLAGS=-p=1 /tmp/wo01-pg-fZfTP063/test go test -trimpath -race -count=1 ./internal/errands ./internal/agentctl/server/process ./internal/agentctl/server/api ./internal/agent/runtime/lifecycle -run 'Test(Errand|InjectedKandevPermissionACPFlow)'
```

The final provider run on the revised product tree passed in 348.40 seconds. The successful edit reached parent session `8f70922d-e562-4a73-b1e3-fbf7b935b59d` once with canonical message `1a95da92-cf0a-4e2f-b7ca-ec83c506e681` and admission `667a330d-ca9a-4f0d-bc3b-173d31d37176`. Both receipt pairs survived restart. The worker stayed at 126 bytes during the post-stop observation while parent/sibling advanced from 106/268 to 120/284. The test checked the assigned edit, tracked and untracked sentinel bytes, two ordinary sessions, isolated worker output, and original-parent readback. The exact provider invocation is the resource-capped command at the start of Results. Its final log is `../evidence/wo01-single-user-20261210/review-final-provider.log`.

Review correction commit `31023657ff` contains the production changes and regression fixtures. Both database adapters passed fresh, replay, CRUD, conflict and transaction conformance. SQL guard passed. The first changed-package lint hook timed out after five minutes with zero findings under the provider test's smaller resource cap. A serial retry with a 6 GiB hard memory limit passed lint, architecture, formatting and commit-message checks. The unindexed idle poll remains an advisory for the scaling owner. The walkthrough is ready for the parent at Review. The ownership ADR remains proposed.

```sh
# From apps/backend, with the disposable PostgreSQL fixture running
systemd-run --user --scope --quiet -p MemoryHigh=3G -p MemoryMax=4G -p MemorySwapMax=256M -p CPUQuota=150% env GOMAXPROCS=2 GOMEMLIMIT=1GiB GOFLAGS=-p=1 /tmp/wo01-pg-fZfTP063/test go test -trimpath -race -count=1 -v ./internal/persistence/storeconformance -run '^TestStoreConformance$/.*/errands'
env GOMAXPROCS=2 GOMEMLIMIT=1GiB GOFLAGS=-p=1 go run -trimpath ./cmd/sqlguard ./internal

# From the repository root, after staging the explicit review paths
systemd-run --user --scope --quiet -p MemoryHigh=5G -p MemoryMax=6G -p MemorySwapMax=256M -p CPUQuota=300% env GOMAXPROCS=3 GOMEMLIMIT=3GiB GOFLAGS=-p=1 git commit -m 'fix(errands): settle pre-allocation stops and retire blocked permissions'
```
