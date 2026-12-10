---
status: draft
system: tasks
created: 2026-11-26
requirements:
  - REQ-TASKS-ERRANDS-001
  - REQ-TASKS-ERRANDS-002
  - REQ-TASKS-ERRANDS-003
  - REQ-TASKS-ERRANDS-004
  - REQ-TASKS-ERRANDS-005
  - REQ-TASKS-ERRANDS-006
  - REQ-TASKS-ERRANDS-007
owners:
  - kandev
---

# Errands v1 System Design

## Purpose and review boundary

The task system owns errand identity, shared-checkout participation, and the return to the originating conversation. Runtime owns process execution; workspaces own repository identity; Office supplies a launch precedent. The [proposed ADR](../../../decisions/2026-11-26-independent-errand-runtime-owner.md) compares independent ownership with ordinary and typed task sessions.

The source trace below uses canonical `kdlbs/kandev` main at `da5492db9ae2e24188a3cc4583cb721c5ce322b8`. The December 3 feasibility probe at `41947b8ec3` demonstrated separate journal keys and found a gap in Linux writer-stop evidence. The public Host Worktree path still requires [Task 01 qualification](../../../plans/errands-v1/task-01-host-worktree.md#linux-qualification).

## Requirement mapping

| Requirement | Design section |
| --- | --- |
| REQ-TASKS-ERRANDS-001 | Public interface; Launch and attachment |
| REQ-TASKS-ERRANDS-002 | Runtime ownership; Environment participation; Output isolation |
| REQ-TASKS-ERRANDS-003 | Terminal reports; Persistence |
| REQ-TASKS-ERRANDS-004 | Parent return |
| REQ-TASKS-ERRANDS-005 | Stop evidence; Recovery |
| REQ-TASKS-ERRANDS-006 | Desktop and phone |
| REQ-TASKS-ERRANDS-007 | Authorization; Bounded reads; Verification |

## Current-source reconciliation

| Contract | Verified source at the base | Required errand change |
| --- | --- | --- |
| Reserve, bind, admit, start | `backendapp/office_run_session_launcher.go:StartRunSession` reserves before `Runtime.Launch`, binds execution, rechecks admission, then calls `StartExecution`. `AdmitExecution` checks claimed Office run, exact attempt, Office identity and pause. | Reuse order, not Office tables or eligibility. Errand-owned admission repeats before allocation, registration, and prompt start. |
| Launch identity | `runtime/lifecycle/manager_launch.go:Launch` coalesces by nonempty task `SessionID`; `execution_store.go:ExecutionStore.Add` indexes it. A supplied task session ID reaches `ensureLaunchSessionStillActive`. | Use a typed owner-attempt launch key. Parent and fabricated session IDs are forbidden substitutions. |
| Attachment | `orchestrator/executor/executor_environment_reuse.go:validateReuseEnvironmentInventoryWithIdentity` validates canonical rows; `applyExecutorRunningMetadata` excludes sibling runtime fields. `runtime/lifecycle/env_preparer_worktree.go:WorktreePreparer.Prepare` has `WorkspaceReuseRequired` attachment. | Extract the canonical attach resolver; do not call the session launcher, copy sibling process metadata, elect a materializer, or prepare a new repository. |
| Journal | `manager_launch.go:launchBuildExecutorRequest` chooses `SessionID`, then falls back to `TaskEnvironmentID` for `DurableJournalOwnerID`. | Explicit worker-attempt journal owner. An empty session plus the shared environment can otherwise collide with another consumer. |
| Durable SQL projection | `lifecycle/durable_delivery_stream.go:AgentDeliveryRepository` is narrow; the task implementation's `sqlite/agent_delivery_owner.go:agentDeliveryLiveOwnerQuery` joins `task_sessions`, `executors_running`, and harness generations. | An errand-owned adapter validates its attempt, stream, submission and attachment. Do not feed invented IDs to the task projector or weaken its checks. |
| Events | `runtime/facade.go:SubscribeEvents` is unsupported. `lifecycle/events.go:agentStreamSubjectID` selects Office run-session or task-session subjects. Office and orchestrator consume common event types. | Project durable output under the errand owner before fanout; route common events explicitly by owner and test every generic consumer. |
| Stop | `StopAgentWithReason` supports detach for some system reasons. `run_owner_persistence.go:validateRunRecoveryOwner` rejects nonempty inventory `TaskID`; recovery can call `stopWorkspaceRuntime`. Standalone stop can address an exact instance. | Dedicated worker stop reason and typed evidence. Preserve attachment and ordinary processes; do not call Office recovery or task teardown as an errand cancellation. |
| Return | `mcp/handlers/message_task_operation.go` receipts require a sender task/session. `messagequeue/auto_sort_merge.go:sortedFoldSender` groups agent entries by sender task. `managed_inputs.go` provides occurrence receipts and server-owned FIFO entries. | Use a service-owned managed input with a distinct errand occurrence and pinned target incarnation, through a new internal adapter, outside plugin installation admission. |
| Latest lifecycle changes | The 24 commits since the seeded base include bounded admission/lifecycle lock fixes and background-work settlement. `tasks/system-design/bounded-session-queue-admission.md` names the current lock order and uncertain-dispatch distinction. | Reuse current admission, never hold it while acquiring a blocking lifecycle lock, and never treat a provider turn boundary as writer-stop proof. |

## Module and interface

Add `internal/errands` with a small service interface used by authenticated MCP handlers, user detail/cancel endpoints, and runtime callbacks. Keep orchestration, persistence, and return retries behind this interface. Backend composition lives in `internal/backendapp`; frontend detail consumes a bounded errand API, not ordinary session projections.

Proposed parent tools:

| Tool | Input | Result |
| --- | --- | --- |
| `start_errand_kandev` | `request_id`, short `name`, `prompt`, optional `assigned_paths`, optional `agent_profile` (ID or unique exact name) | `errand_id`, execution state, requested/effective profile, `replayed` |
| `get_errand_kandev` | `errand_id`, optional output `after` cursor and `limit` | brief, profiles, execution/return state and reason, bounded output page, terminal report, next cursor |
| `list_errands_kandev` | optional cursor and limit | originating-session errand summaries, no transcript bodies |
| `cancel_errand_kandev` | `errand_id` | current state, stop proof status, partial-edit notice |

The launch principal binds the return task, session, queue incarnation and authority. An explicit qualified concrete selector wins. Otherwise inherit the origin’s verified selection, or reuse it for an explicit matching logical profile. Reject ambiguous, unsupported or fresh dynamic selections before allocation. Pin requested, logical and concrete profile/model before dispatch and reuse them on retry. Qualification requires the live attach, durable output and scoped stop gates.

New internal seam, with structs defined in `internal/errands`:

```go
Start(context.Context, ParentPrincipal, StartRequest) (StartReceipt, error)
Get(context.Context, ReadPrincipal, GetRequest) (DetailPage, error)
List(context.Context, ReadPrincipal, ListRequest) (SummaryPage, error)
Cancel(context.Context, CancelPrincipal, string) (CancelReceipt, error)
```

Worker completion is a separate internal capability: `complete_errand_kandev(outcome, summary, evidence, touched_paths, decision_needed)`. The principal binds it to one errand, attempt and submission. This records a report candidate, not permission to message another session or continue the worker. Repeating the same candidate is a read; changing it conflicts. Limit brief/report text to 16 KiB each; limit evidence and path arrays to 50 entries each within that bound. Oversized reports are rejected with guidance to reference paged output; deterministic failure reports obey the same limit.

## Runtime ownership

Add `ExecutionOwnerErrand` and immutable errand/attempt identity alongside existing task and Office owners. Keep task affiliation and environment attachment separate from `AgentExecution.SessionID`, which remains an ordinary task-session identity. Runtime launch exclusion, execution lookup, inventory correlation, recovery guards, journal paths and MCP authentication all use a namespaced owner-attempt key for errands. Neither the parent session nor the environment ID is that key.

Extend owner admission dispatch and registration to preserve the exact supplied typed owner; do not reconstruct errands from Office fields. Errand admission checks task liveness, initiating incarnation at initial admission, current attachment generation, unchanged attempt/phase, cancellation, and effective profile. After start, a parent becoming terminal prevents return but does not pretend its worker stopped; task cleanup owns that stop obligation.

The existing inventory's historically named `session_id` can hold the namespaced errand-attempt correlation key just as Office uses its run-session key. It is not a `task_sessions` row. Keep legacy task-session affiliation fields empty on the worker; durable owner metadata and the errand attachment carry task affiliation. Inventory lookup/stop validates the complete typed owner. Task cleanup discovers active errand attachments explicitly, rather than depending on an ordinary session enumeration. Do not repurpose Office `RunID`/`RunSessionID`.

## Environment participation

Extract a read/validate attachment operation from the canonical environment reuse path. It accepts the existing parent selection and returns a snapshot of environment ID, canonical owner task ID, ownership generation, executor/profile, selected repository/worktree IDs, canonical paths, layout and inventory identity. Use the environment's recorded branch identity, not a newly mutable comparison base. No prepare, repair, pull, reset, branch switch, worktree create, or fresh environment election is allowed.

Persist an active attachment on the errand attempt under the same task cleanup and environment-generation barrier used by archive/delete and ownership transfer. Lock affected task/environment identities in stable order on PostgreSQL; recheck after obtaining locks. Allocation is allowed only after this participant is visible. Track phases `reserved`, `allocating`, `bound`, `starting`, and `settled` on that durable attempt, with compare-and-swap versions and an allocation token written before external allocation.

Cleanup first closes admission for the generation and requests cancellation for all its live errand attachments, including allocated-but-not-bound attempts. It waits for positive stop/absence evidence before releasing the environment. If allocation returns after cancellation, the callback binds only its own token and stops that exact instance; no prompt can start. A cleanup timeout remains a pending cleanup obligation. An ownership transfer cannot pass an active attachment without stopping it first or explicitly preserving it under a reviewed transfer contract; v1 chooses stop-first and rejects conflicting transfer until settled.

Crash between allocation and binding is reconciled by durable owner metadata and runtime inventory keyed by the attempt. Absence of an in-memory registration is insufficient. Keep the participant until reconciliation proves that no worker can allocate late or continue writing. Process stop releases runtime participation; retained transcript and return obligations have their own lifetimes.

## Launch and attachment flow

1. Authenticate parent, validate cheap input/support, claim `(parent_session_id, incarnation, request_id)` and immutable request fingerprint. Return the durable ID in `starting`; launch happens in service-owned background work after commit, independent of the MCP request's cancellation.
2. The owned launch worker resolves/pins the concrete profile, validates the existing checkout, reserves its attachment and allocation token, and repeats admission before calling `Runtime.Launch` in attach-only mode.
3. Allocate the exact worker using the namespaced owner key and a fresh provider context. Persist execution identity, inventory proof, stream/submission identity, and attachment before `StartExecution` can dispatch the one brief. Admission runs again at registration and immediately before process/prompt start.
4. Project worker output durably, then publish owner-specific detail updates. On report candidate, blocked interaction, failure, or cancellation, close further prompt/tool admission and request exact-worker stop. Settle only with the matching outcome and stop evidence.
5. Atomically commit the terminal outcome and outbox row. Deliver the immutable report to the pinned originating session, or retain a visible pending/unavailable return.

The first slice proves this path through the real public MCP entry, a dirty task checkout, a live sibling, and a worker that performs tools. A deterministic standalone mock covers the race matrix, then a concrete configured Codex ACP profile must prove edit/report/exact-worker cancellation before the gate opens. Record actual profile, model, bridge/transport version, platform and writer-stop evidence. An API-only fake or mock-only provider qualification does not satisfy the gate.

## Output isolation

Select a delivery adapter by typed owner before any task canonical projector runs. For errands, record raw durable frames and normalized transcript effects under `(attempt_id, stream_id, sequence)`; advance a contiguous projected cursor transactionally. Validate execution, submission and owner generation for every frame. Duplicates do not reapply effects; gaps trigger journal replay and a visible reconnect state. Acknowledge agentctl only after the SQL durability barrier and committed projection, using the existing journal protocol rather than a second transport.

Keep errand submission/generation state in the errand store. The current task delivery repository joins `task_sessions` and is therefore not an errand adapter. The shared lifecycle protocol may need a narrow owner-store selection extension; ordinary task generation and receipt admission retain their existing implementation and checks. Task 01 must demonstrate output isolation at this seam, including two workers on one environment with distinct journal owners.

Explicitly route stream, status, usage, permission, background-work, file/worktree, process and context events. Errand events use an errand/attempt subject; common subscribers branch by owner before any task or Office side effect. No empty-TaskID heuristic may turn an errand into an Office run. Shared filesystem changes remain visible through environment-owned Git/files observation, with no synthetic task-session tool event. Worker usage retains attribution to its effective profile and errand owner; it does not inflate the parent's turn usage.

Create one lightweight `errand_ref` parent transcript anchor at admission. It holds only the errand ID and brief label, is excluded from provider prompt history, and renders state from bounded errand summaries. The terminal report enters parent context once through normal queue dispatch. State/detail notifications do not create new transcript messages. Ordinary session lists, statussummary authoritative rebuilds, tabs and counts keep their existing population.

## Terminal reports and stop evidence

Execution states are `starting`, `running`, `stopping`, `stop_unconfirmed`, `succeeded`, `blocked`, `failed`, and `cancelled`. The last four are terminal. A durable terminal-intent compare-and-swap arbitrates report/finish against cancel before asynchronous shutdown. If a report wins first, cleanup continues toward that outcome; if cancel wins first, later successful reports cannot replace it. Publish the terminal outcome only after worker quiescence is proved; expose the intended outcome alongside stopping/unconfirmed when useful.

The completion tool supplies a candidate report. A permission or question event supplies a blocked candidate with available evidence; retire that exact interaction without answering it and stop the worker. A provider exit without a candidate creates a failed report with a short diagnostic and references to retained output. Never synthesize success from arbitrary last text. Known touched paths come from worker-reported/tool evidence, labelled as such; the combined Git diff is not authorship proof.

Use exact standalone instance shutdown and the runtime's contained process/job tracking. Add a dedicated stop result carrying owner, execution, allocation token, stop reason, and proof class. Positive proof is either no-allocation evidence under closed admission, or confirmed exact-instance process and subprocess teardown, including tracked background work. Retain proof in SQL before removing runtime inventory. A success-shaped stop response without that evidence is unconfirmed.

Do not use task archive, environment stop, shared standalone-daemon shutdown, Office recovery teardown, or detach-only reasons to stop an errand. A missing instance, provider turn end, journal EOF, or disconnected agentctl is not proof. Linux process-group evidence can supplement recovered proof under the [existing ADR](../../../decisions/2026-11-02-agent-process-group-termination-proof.md); unsupported or escaped writers leave stop unconfirmed. Do not widen that ADR's containment guarantee. Partial edits remain in place.

### Linux Host Worktree stop proof

The [single-user Linux stop contract](../../../decisions/2026-12-03-linux-errand-writer-containment.md) binds one private cgroup v2 service and slice to each Codex ACP attempt. Before allocation, verify host support and coverage of all enabled checkout writers. Reserve the attachment and token. Retain the slice directory and events handles, launch the provider inside the service, and bind both invocation identities. Keep management handles outside the worker. Before ACP initialization, seal the profile, deny host filesystem and terminal operations, and expose only data-only completion. Codex shell, patch and terminal input execute within the service. Verify the receiver and completion principal before dispatch.

The trusted same-account manager closes placement and prompt admission, drains in-flight allocations, stops the exact bound service, and verifies `populated=0` on its retained slice. The receipt binds proof class, attempt, token, execution, agentctl incarnation, host boot and cgroup object identities.

Teardown can append journal frames after report submission. Drain producers and retain the stopped allocation, its open journal object and final sequence. Keep ordinary inventory replay rules in force. The authenticated control route checks the token, stopped boundary, execution, attempt, submission, stream and harness generation before serving bounded read-only pages. Project contiguous frames through the final sequence. Check that sequence against the SQL cursor in the terminal and outbox transaction. Release the handle only after the commit is durable. A missing page, changed owner or unavailable object retains the attachment and candidate. Retry eligible failures against the original allocation.

After backend restart, use the committed receipt or reconnect to the same manager incarnation and retained handle. A recreated pathname, recycled object number, missing handle or incomplete writer coverage leaves `stop_unconfirmed`. Keep the attachment and block checkout release. A stale cancellation cannot act on a successor's domain. The existing closed-admission proof still settles an attempt that never allocated. Detail and summary responses carry a bounded `recovery_reason` until reattachment or settlement.

## Parent return

Terminal transition writes an immutable payload, its digest, and a single outbox identity `errand:<id>:result:v1`. Capture the target task/session/incarnation, host-minted input ID and stable parent transcript message ID in that row. Payloads contain outcome, evidence and uncertainty, not raw transcripts. Delivery status is independent of execution: `pending`, `queued`, `accepted`, `unavailable`, or `uncertain`, with a stable reason and receipt ID. `accepted` means provider prompt acceptance, not parent reasoning completion.

The observable once-only return is one canonical parent-conversation report row and one identified queue receipt, committed together at successful return admission. Extend the internal managed-input transaction narrowly to insert that stable report row with the FIFO entry and receipt; dispatch reuses it through `MetadataDurableTranscriptMessageID` rather than writing another message. The immutable message ID is unique, and retries validate its origin, errand and digest. Before admission, the terminal report is available in detail; after admission, the canonical row is visible even while waking the parent remains pending or uncertain.

A backend adapter uses `messagequeue.ManagedInputStorage` with a new internal `errand` origin, an empty coalesce key, immutable occurrence identity and `QueuedByServer`. Extend validation internally without exposing that origin through plugin input admission. Existing server/durable entries are Auto-merge barriers; keep separate errands unmergeable through automatic and manual queue operations. Add explicit errand provenance to the immutable payload/receipt and projected parent message. Do not claim a sender task-session receipt or call `message_task_kandev` as the parent.

Outbox-to-queue transfer is retryable by identity: admission atomically creates the queue row and managed receipt, then the outbox records that receipt. A crash between those commits is reconciled by reading the exact receipt and fingerprint before retry. No mutable "latest report" lookup is allowed. Queue-full and pre-dispatch acquisition timeout leave the outbox pending. After any external dispatch may have begun, preserve the attempted receipt and use existing submission/acceptance reconciliation; never turn uncertainty into an automatic resend. If the user clears/removes an admitted return, retain its receipt, show return unavailable with a user-removal reason, and do not recreate the input automatically; the report remains inspectable.

Qualified runtime transports must carry a stable submission identity and support receipt/journal reconciliation or idempotent submission to agentctl. Reuse that exact submission identity after a lost acceptance acknowledgment only when its protocol proves replay safe. If the provider-side handoff cannot be reconciled, retain the canonical report row and mark wake uncertain without a second prompt; do not promise exactly-once model reasoning. A transport with no identified submission or reconciliation is ineligible at start, while an admitted transport can still become uncertain after contact or evidence is lost.

Run queue mutations under `WithSessionAdmission` and its current 30-second acquisition budget. Do not nest a blocking lifecycle lock inside it. Wake through the existing queue notifier/drain path, which rechecks normal prompt eligibility and barriers. Do not use unpinned `ProcessOnTurnStart`, primary fallback, or session creation. An eligible idle parent can wake; a busy parent queues behind existing input; a question/permission-blocked or manually stopped parent cannot be interrupted. A terminal/missing/incarnation-mismatched parent makes return unavailable; the report remains in errand detail.

Terminal task state, archive, deletion, parking, pending workflow moves, manual stop and question barriers are checked at both admission and actual dispatch. The report is data, never a completion signal or a title/workflow mutation. Preserve the existing completion/autopilot gates if the parent later chooses an action after reading it. Outbox retry owns its context, backoff and joinable shutdown; cancellation of one caller does not cancel other admitted returns.

## Persistence and recovery

Use additive errand-owned tables in the shared database, registered as a required schema owner and store-conformance adapter. Proposed records:

| Record | Identity and durable contents |
| --- | --- |
| `errands` | UUID, parent task/session/incarnation, request ID/fingerprint, brief, assigned paths, requested/logical/concrete profile, state/version, terminal intent/report/digest and timestamps. Unique origin retry key. |
| `errand_attempts` | UUID, errand ID, attempt number, allocation token/phase, exact execution and runtime proof, environment owner/generation and inventory selection, submission/stream/runtime generation, replay/projected/ack cursors, cancellation and stop evidence. One active attempt per errand. |
| `errand_events` | Attempt/stream/sequence key and canonical frame. |
| `errand_display_chunks` | Attempt/stream/sequence/byte-offset key, display kind, total display length, and at most 8 KiB of UTF-8 bytes per row. The chunks commit with the canonical event and follow its deletion lifetime. |
| `errand_returns` | Unique errand/result version, host input and parent message IDs, immutable target/payload/digest, receipt, state, retry time and fenced delivery claim. |

V1 does not retry an edit in a new attempt automatically. On restart, enumerate indexed active attempts and due returns only. Reattach authenticated retained execution if exact owner, process, submission and generation match; replay contiguously before processing terminal evidence. If continuation cannot be proved, stop/reconcile the predecessor and report interrupted failure after confirmation. Unknown runtime state remains stop unconfirmed; a missing row is not absence proof. Reconcile pending report candidates before constructing failure output.

SQLite and PostgreSQL use the same uniqueness and compare-and-swap invariants. Replay migrations on populated databases, register with `requiredstores`/`storeconformance`, and update the explicit-tag upgrade fixture/manifest. Follow existing database/advisory lock and durability-barrier helpers. New errand adapter queries must not bypass authorization or task cleanup fences.

Retention follows task history for v1; there is no new retention setting. Archive keeps inspectable history and closes active admission. Deletion uses the existing cleanup-job/tombstone mechanism to retain exact owner, stop and return identities while obligations remain. Suppress delivery to deleted origins. Delete errand output only after stopping/reconciling participants and retiring return obligations, then let the existing authenticated storage maintenance own journal cleanup. Backend shutdown cancels and joins launch/return workers; it never deletes an unresolved attachment. Process survival follows the configured runtime contract, not a new errand-specific survival toggle.

## Authorization

Parent tools derive the initiating session from authenticated MCP context and require that session's task access and eligible state. Agent inspect/cancel/list is scoped to that origin, not any session in the workspace. User endpoints use existing task read/write authorization; users authorized for the task can inspect/cancel regardless of which UI tab is open. Verify authorization again for reconnect subscriptions and page cursors. Foreign identifiers return the existing non-disclosing access error.

Worker MCP authentication carries the typed owner and permitted tool profile. It can read the scoped task context and use approved workspace tools plus its own completion capability. Deny task/session creation, arbitrary messaging, title/workflow/completion mutations, nested errands and user-question/approval creation. A provider-native permission request still becomes a terminal blocker. Profile auto-approve must not elevate a protected action beyond the parent-authorized task policy. Shared filesystem access is not a sandbox: assigned paths do not prevent conflicting edits or shell effects.

## Bounded reads

Lists use `(parent_session_id, incarnation, created_at, id)` and output uses `(attempt_id, stream_id, sequence)`. Active attempts and due returns use state/due-time indexes. Pages default to 50 records and cap at 200 records or 64 KiB. Output reads sequence keys with one lookahead, then bounded UTF-8 slices from the task display projection or canonical agent frame. A transactional schema migration backfills display bytes in key order in bounded batches. Cursors bind scope and attempt.

Parent hydration resolves only visible `errand_ref` IDs in a bounded batch; it never joins full transcripts or all finished errands. Do not make task status, tabs, boot payload, or summary rebuilds call errand history. Keep a fixed-size page cache, evict on parent change/access loss, and reconcile owner revision on reconnect. Completed history is loaded explicitly. The performance gate records browser bytes/hydration and server rows materialized separately at 0, 1,000, and 10,000 completed errands.

## Desktop and phone

For agent-authored task links, carry an optional positive errand total in the authorized task overview. Maintain the total as part of errand admission and removal. Replays, attempts and state changes do not increment it. Preserve the zero-errand payload and query budget. `ReferenceBadges` reads the target’s loaded overview through `useTaskReferenceDetails` and pluralizes the label with i18next. Opening a preview requires no request, subscription or history scan. Touch navigation exposes the total in the destination task details. [Agent task reference design](../../ui/system-design/agent-task-references.md)

Use the existing restrained workbench, `@kandev/ui` primitives, chat renderer and shared domain hooks. The entry shows name, effective profile, text state, brief/summary excerpt and Inspect; cancellation is available in detail and in a visible active-entry action. There is no manual Start action. On desktop, open a read-only side detail surface alongside the parent's conversation; one transcript region scrolls under a fixed brief/status header.

On phone, tapping the entry opens a dedicated full-height detail surface with Back. Output depth makes this primary content rather than a stacked picker or a compressed side pane. Follow `task/task-layout.tsx` for separate phone composition and `task/mobile/session-task-switcher-sheet.tsx` for shared state, focus-return and header conventions. A fixed status header and safe-area-aware footer surround one internal output scroll region using dynamic viewport height. Cancel/Retry stop remain visible at 44 px minimum targets; inactive terminal actions are removed. Back restores parent position and focus.

Both views share the errand view model, requests, cursor cache and action handlers. Initial loading shows a stable skeleton, no output shows a waiting state, failed page loads show Retry, denial clears cached output, and reconnect resumes from the last committed cursor. Stop unconfirmed shows the reason and Retry stop; blocked shows evidence and the required decision with no reply box. Return pending/unavailable is separate from successful work. Use i18next in all supported locales, accessible names, visible focus and text/icon state; no hover-only control. [UI-01 and UI-02 previews](../../../plans/errands-v1/plan.md#ascii-ui-preview) define the structural composition.

## Observability and verification

Structured logs carry errand, attempt, task, origin, execution, environment generation, stream, submission and return identities without prompt/secret bodies. Add bounded outcome counters for start/replay/conflict, stop proof/unconfirmed, projection gaps, and return pending/queued/accepted/unavailable/uncertain; identifiers are never metric labels. Update `docs/agent-observability.md` when implemented.

Tests cross authenticated MCP/user endpoints with real SQL and runtime seams. The first Host Worktree proof uses an actual tool-running mock worker, dirty files and a live sibling, measures zero ordinary worker rows/projections, distinguishes two journal owners, and verifies that cancellation stops the worker writer while other writers continue. Later fault tests reopen fresh services/stores around allocation, binding, result commit, queue acknowledgment and provider acceptance. Desktop and `mobile-chrome` Playwright flows prove user outcomes and geometry; fixed-page benchmarks and populated SQLite/PostgreSQL upgrades complete the package. Exact commands and AC mappings live in the [work orders](../../../plans/errands-v1/plan.md).

## Related contracts

- [Environment reuse](additional-session-workspace-reuse.md) and [generation-fenced ownership](../../../decisions/2026-09-04-generation-fenced-task-environment-ownership.md).
- [Bounded session admission](bounded-session-queue-admission.md) and [queue admission](queue-admission.md).
- [Independent owner proposal](../../../decisions/2026-11-26-independent-errand-runtime-owner.md).
