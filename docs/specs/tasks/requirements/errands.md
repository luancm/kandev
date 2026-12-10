---
status: active
system: tasks
created: 2026-11-26
owners:
  - kandev
---

# Errands v1 Requirements

## Overview

A parent agent delegates one bounded investigation, check, or edit while it continues working. The user follows that work from the originating conversation, and the parent receives one short report it can act on. The task system owns the contract because the task supplies the checkout and the originating task session supplies the return address; Office is a runtime precedent, not the product owner.

This is a draft design package for review. Implementation begins with the [Host Worktree work order](../../../plans/errands-v1/task-01-host-worktree.md); the remaining work depends on its demonstrated launch, output isolation, return, and worker-only cancellation.

## Terminology

- **Errand:** one parent-issued brief with one durable identity, one worker execution, and one terminal report.
- **Originating session:** the exact conversation that issued the brief, including its immutable incarnation. A different primary or newer session is not a substitute.
- **Worker:** the agent carrying out the errand in fresh context, with the task's existing checkout available.
- **Blocked:** a terminal outcome containing partial evidence and the decision or permission needed. Continuing requires a new brief.
- **Stop unconfirmed:** cancellation was requested, but the system lacks evidence that the worker and its owned writers stopped. This is not a terminal cancellation.

## Requirements

### REQ-TASKS-ERRANDS-001: Parent-issued bounded work

**Intent:** delegate a self-contained outcome without creating another interactive conversation.

- **AC-TASKS-ERRANDS-001.1:** An authenticated, eligible task agent shall start an errand using a brief and retry identity, receive a durable errand ID without waiting for worker execution, and retain the ability to continue its own turn. The response shall identify the requested and resolved profile, or show resolution as pending.
- **AC-TASKS-ERRANDS-001.2:** An identical retry from the same originating session shall return the original errand ID; reuse of that identity with a changed brief or profile shall fail without another execution. The worker shall receive the brief, assigned paths, and repository instructions in fresh context, rather than the parent's conversation history.
- **AC-TASKS-ERRANDS-001.3:** V1 shall admit qualified Host Worktree attachments only. An unsupported executor, incompatible profile, missing or changing checkout, or inactive task shall fail visibly without provisioning a replacement checkout or silently selecting another profile. A host that cannot account for all writers available to the selected profile shall report that profile unavailable before starting its worker. An explicitly selected profile takes precedence. Otherwise use the parent's compatible profile and expose the concrete selection. The MVP can reuse the origin’s pinned dynamic selection. A request requiring fresh dynamic routing reports an unsupported selector before starting a worker.

### REQ-TASKS-ERRANDS-002: Shared checkout with independent work

**Intent:** use the already materialized checkout without turning workers into ordinary task conversations.

- **AC-TASKS-ERRANDS-002.1:** A worker shall see pre-existing dirty and untracked files and make its edits directly in the same selected checkout as its parent. Starting, finishing, failing, or cancelling an errand shall preserve existing files and the usability of the parent and sibling sessions. Assigned paths are a coordination agreement, not exclusive filesystem ownership.
- **AC-TASKS-ERRANDS-002.2:** Each worker shall have independent runtime, transcript, and tool-event identity. Its tool events shall cause zero ordinary conversation tool projections, session-tab updates, or task-session summary rebuilds. Workers shall create zero ordinary task-session records; only the bounded parent entry and terminal report belong in the originating conversation.
- **AC-TASKS-ERRANDS-002.3:** Cancellation, task archival/deletion, or checkout ownership changes shall fence delayed starts. A task's cleanup shall account for active attached workers before releasing the checkout, and stale owners shall not start, resume writing, publish terminal results, or stop successor executions.

### REQ-TASKS-ERRANDS-003: One evidenced report

**Intent:** return useful findings without importing the worker's whole transcript.

- **AC-TASKS-ERRANDS-003.1:** A successful worker shall return one concise report with the outcome, relevant paths or source references, checks and observed results, touched files where applicable, and remaining uncertainty. Failure without useful output shall be visible as a failure, not reported as success.
- **AC-TASKS-ERRANDS-003.2:** A worker needing a decision or permission shall terminate as blocked with partial evidence and the decision needed. Its pending interaction shall be retired without authorizing the protected action or leaving an interactive worker waiting for a reply.
- **AC-TASKS-ERRANDS-003.3:** The outcome and pending parent return shall become durable together. Each errand shall retain its own immutable payload and receipt across duplicate completions, lost acknowledgments, reordering, and restart. Replaying errand A after errand B finishes shall never return B's payload or create another A report.

### REQ-TASKS-ERRANDS-004: Return to the originating conversation

**Intent:** wake or queue only where the result belongs.

- **AC-TASKS-ERRANDS-004.1:** A busy originating session shall receive the report in its existing queue; an eligible idle originating session shall wake through normal prompt admission. Existing queued user input, questions, permissions, and workflow/manual-stop barriers shall retain their authority. Returning a report shall not itself change the workflow step, title ownership, completion policy, or autopilot policy.
- **AC-TASKS-ERRANDS-004.2:** With Auto-merge enabled or disabled, reports from separate errands shall retain distinct identity, payload, provenance, and receipts. Queue capacity or admission contention shall leave a pending, inspectable return for later retry. Uncertain dispatch shall require reconciliation before retry.
- **AC-TASKS-ERRANDS-004.3:** A stopped, failed, completed, replaced, deleted, or otherwise ineligible originating session shall not be replaced by a primary or sibling conversation, nor restarted to receive the report. The outcome shall remain inspectable for an authorized user while its task history is retained, with return state and reason visible.

### REQ-TASKS-ERRANDS-005: Worker-only cancellation and recovery

**Intent:** let a user stop delegated work without sacrificing shared edits or other agents.

- **AC-TASKS-ERRANDS-005.1:** Repeated cancellation shall be idempotent. Cancellation before allocation shall prevent execution. After allocation, show stopping while the exact worker and all programs that write on its behalf are being stopped. If any writer is unaccounted for, show stop unconfirmed and retain the checkout attachment. A missing runtime lookup, closed stream, or completed provider turn alone shall leave stop unconfirmed. A confirmed cancellation shall leave the parent and siblings able to keep writing.
- **AC-TASKS-ERRANDS-005.2:** Completion and cancellation shall select one durable outcome. A winning cancellation shall prevent a later successful completion; an already committed terminal result shall remain unchanged. Partial edits and known touched paths shall remain inspectable, and the UI shall explain that edits may remain.
- **AC-TASKS-ERRANDS-005.3:** Backend restart or transport detach shall reconcile the original worker identity, persisted output, and pending return. It shall never repeat an uncertain edit automatically. Unknown predecessors shall stay unresolved until evidence establishes their state; the user shall see a recovery or stop-unconfirmed reason.

### REQ-TASKS-ERRANDS-006: Parent entry on desktop and phone

**Intent:** inspect and cancel from the conversation where the brief was issued.

- **AC-TASKS-ERRANDS-006.1:** Desktop and phone shall show an errand entry with its name/brief, effective profile, execution state, return state, and terminal summary. Opening it shall show read-only, paged worker output, the full brief, evidence, and known touched files; transcript content shall load on demand.
- **AC-TASKS-ERRANDS-006.2:** Both surfaces shall provide reachable inspect, load-more/retry, and cancel controls. They shall distinguish starting, running, stopping, stop unconfirmed, success, blocked, failure, and cancelled, as well as pending and unavailable return. Loading, empty output, reconnect, and access-denied states shall be explicit.
- **AC-TASKS-ERRANDS-006.3:** Phone detail shall use a full-height surface with Back, one output scroll region, safe-area clearance, no document horizontal overflow, and touch targets at least 44 px. Desktop shall retain the surrounding conversation while detail is open. Keyboard focus shall return to the entry on close, and copy shall use supported translations and non-color state cues.

- **AC-TASKS-ERRANDS-006.4:** On hover or keyboard focus, an agent-authored task reference shall show the referenced task’s positive errand count beside its session count. Count each retained errand started by that task once across its sessions and execution states. Omit the badge when the count is zero or unavailable. On touch, one tap opens the task, where the same count is available.

### REQ-TASKS-ERRANDS-007: Authority and bounded history

**Intent:** keep delegation scoped and keep ordinary tasks inexpensive.

- **AC-TASKS-ERRANDS-007.1:** Origin identity shall come from authenticated caller context. Only the originating parent agent and authorized users of that task shall inspect or cancel the errand; a sibling agent or foreign task shall be denied. Workers shall report only for their own errand and shall not issue nested errands, send arbitrary task messages, or control task/session lifecycle through built-in tools.
- **AC-TASKS-ERRANDS-007.2:** Errand lists and output shall have cursor and byte bounds. At fixed page size, adding 1,000 or 10,000 finished errands shall not cause ordinary session reads or parent hydration to materialize full worker history. With no errands, ordinary payloads and query counts shall remain equivalent to the pinned upstream fixtures.
- **AC-TASKS-ERRANDS-007.3:** Existing populated SQLite and PostgreSQL stores shall upgrade and restart with ordinary session, prompt-retry, queue, and workflow behavior preserved. Task deletion shall retain the evidence needed for any unfinished stop or uncertain delivery until those obligations settle.

## Out of scope

Manual launch, interactive worker follow-ups, nested delegation, isolated private patches, automatic commits or PRs, promotion to subtasks, other executor types, and an executor-agnostic kill guarantee. The single-user Host Worktree profile trusts other same-account sessions to leave the worker service alone. V1 uses the runtime's qualified process containment; an escaped or otherwise unaccounted writer cannot be called confirmed stopped. Qualification evidence, rather than a provider name alone, determines which Host Worktree profiles are offered.

## Implementation Plans

- [Errands v1](../../../plans/errands-v1/plan.md)
