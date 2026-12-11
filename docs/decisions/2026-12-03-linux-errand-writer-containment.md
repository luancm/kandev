# ADR-2026-12-03-linux-errand-writer-containment: Prove a Linux errand's writers have stopped

**Status:** accepted
**Date:** 2026-12-03
**Area:** backend, protocol

## Context

An errand shares a dirty Host Worktree with its parent and siblings. When cancellation succeeds, those sessions must be able to keep editing with confidence that the cancelled worker has stopped writing.

Work order 01's probe at `41947b8ec3` stopped one real Codex ACP 2.12.1 instance. The observed shell writer exited, but the provider had launched it in a different Linux process group and OS session from the bridge. Agentctl attested only the bridge group. A successful instance stop or a provider acknowledgment covering its listed terminals leaves other writers unaccounted for. The accepted [process-group decision](2026-11-02-agent-process-group-termination-proof.md) defines exactly what the existing evidence covers.

## Decision

On a qualified Linux Host Worktree, let standalone agentctl own one private cgroup v2 domain for each errand attempt. For the first profile, the systemd user manager starts a dedicated worker service inside an attempt-specific slice. Agentctl holds the slice open independently of the worker service so it can observe an empty subtree after stopping that service. For the single-user MVP, other processes under the operator’s account are trusted to leave the worker service alone. The worker itself must lack access to service management and membership controls. The shared runtime owns protected launch and verified stop for qualified executions. Errands select the execution, persist the result and deliver the report. Keep agentctl, parent, siblings and other attempts outside the attempt's domain. Admit only a profile whose checkout-writing tools can all run inside it. A host-side tool that can delegate writes beyond that boundary makes the profile ineligible. [Systemd cgroup delegation](https://systemd.io/CGROUP_DELEGATION/)

Start the provider as the service payload so it is in the domain before it can launch a tool. Descendants inherit membership even when the provider gives a shell its own process group. Agentctl retains the kernel object and its binding to the allocation while the attempt can write. Qualification covers the real profile with its ordinary sandbox and tool permissions. [Systemd slice units](https://www.freedesktop.org/software/systemd/man/latest/systemd.slice.html)

After closing admission and draining outstanding starts, stop only the bound subtree and read its recursive population. A confirmed stop requires an empty subtree with the placement fence still closed. Persist that evidence against the exact attempt before releasing its checkout attachment. The manager stops the bound worker service and observes recursive live membership through the retained slice's `cgroup.events` file. [Linux cgroup v2 interface](https://docs.kernel.org/admin-guide/cgroup-v2.html)

## Consequences

The December 8 experiment used the existing user manager while Kandev ran with `Delegate=no`. The bridge and its ordinary shell writer shared the temporary service despite having different process groups. After stop, the same active slice reported zero live processes while two external shell controls kept writing. Product admission also requires demonstrated protection of the manager and coverage of the profile's enabled tools. Qualify the worker restriction on disposable task data with real parent and sibling sessions. After allocation, uncertain ownership or an unavailable receipt keeps the stop unconfirmed and the checkout attached.

## Alternatives considered

- **Existing process-group or provider close evidence.** The real provider run included an ordinary writer beyond the recorded process group. The provider close response supplied no receipt for the complete set of writers.
- **Stop the shared standalone service.** Its lifetime includes the parent and siblings, whose writes must continue.
- **Leave an unqualified profile ineligible.** Refuse allocation on hosts without protected placement or when enabled writing tools can escape the domain. The qualified Codex ACP profile can launch when the host and profile meet the contract.

This decision adds a proof class to the [independent errand owner proposal](2026-11-26-independent-errand-runtime-owner.md). The [system design](../specs/tasks/system-design/errands.md#linux-host-worktree-stop-proof) defines the receipt and recovery boundary. [Work order 01](../plans/errands-v1/task-01-host-worktree.md#linux-qualification) owns qualification.
