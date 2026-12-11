# ADR-2026-11-26-independent-errand-runtime-owner: Independent workers attached to task environments

**Status:** accepted
**Date:** 2026-11-26
**Area:** backend, protocol, frontend

## Context

An errand is one brief and one report, while an additional task session is an interactive conversation. The exploration in task `553c9e11-3093-40aa-96c0-d4b3440c6713` reports that typed session prototypes required pervasive exclusions and incurred ordinary-history costs; those reports are regression inputs, not measurements of this design.

At canonical upstream `da5492db9ae2e24188a3cc4583cb721c5ce322b8`, Office establishes an independent runtime owner, but its admission and recovery assume Office records and an empty task affiliation. Task environment attachment, durable event admission, and runtime journal identity also retain task-session assumptions. Reusing Office unchanged or inventing a task-session ID would conceal rather than resolve those contracts.

## Decision

Give errands their own durable records and a typed runtime owner. Carry task affiliation and a generation-fenced attach-only checkout reference separately from task-session identity. The task remains the checkout's cleanup authority; the errand owns its exact worker process, output, submission, and return obligation.

Use the existing runtime launch protocol, agentctl journal protocol, standalone process controls, and parent queue. Add the owner-specific admission, event projection, and stop evidence they need. Register the worker as an active environment participant under the task cleanup barrier before allocation; neither a nil session ID nor a shared environment ID is a sufficient runtime/journal key.

Persist an immutable terminal payload and return obligation together. Return through the shared FIFO as a service-owned, non-coalescing managed input pinned to the initiating task-session incarnation. Do not impersonate the parent to use the peer-message send-operation store.

The [Host Worktree qualification](../plans/errands-v1/task-01-host-worktree.md#results) demonstrated a dirty-checkout edit, isolated worker output and one return at the initiating session. A separate cancellation stopped the worker while the parent and sibling continued editing. The [Linux containment decision](2026-12-03-linux-errand-writer-containment.md) describes the qualified single-user host and its trust boundary.

## Consequences

Ordinary session queries cannot accidentally accumulate worker rows. Runtime ownership must now be explicit in launch exclusion, recovery inventory, journal identity, event routing, and cleanup. Errand output needs its own durable projection adapter because the current task projector validates through `task_sessions`. These are real costs of the requested separation.

The return path reuses durable FIFO admission and existing barriers. A queue receipt proves admission, not that the parent understood the result; uncertain provider dispatch remains unresolved rather than being resent blindly. Stop confirmation is evidence about the exact contained worker and its writers, never a successful lookup deletion or foreground turn end.

## Alternatives considered

1. **Ordinary additional session.** Deep existing launch and transcript support, but wrong interactive lifecycle and ordinary-history population for one-shot work.
2. **Typed task session.** Smaller initial runtime change, but every session reader, summary, tab, projection, and future consumer must preserve the exclusion. Reject for v1 unless the independent-owner proof fails and a later review explicitly changes the contract.
3. **Office run owner unchanged.** Reuses reservation shape, but Office eligibility, blank task ownership, recovery teardown, and journal fallback do not grant safe shared-checkout authority.
4. **Utility invocation.** Suitable for bounded tool-free inference; does not provide this task-checkout tool loop, durable worker transcript, and explicit writer-stop contract.

## Related contracts

- [Errand requirements](../specs/tasks/requirements/errands.md) and [system design](../specs/tasks/system-design/errands.md).
- [Task-owned worktrees](2026-08-08-task-owned-worktree-lifetime.md).
- [Generation-fenced environment ownership](2026-09-04-generation-fenced-task-environment-ownership.md).
- [Original-owner termination proof](2026-11-02-agent-process-group-termination-proof.md).
