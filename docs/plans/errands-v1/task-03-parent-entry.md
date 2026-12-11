---
id: "03-parent-entry"
title: "Inspect and cancel from desktop and phone parent entries"
status: pending
wave: 2
depends_on:
  - "01-host-worktree"
plan: "plan.md"
requirements:
  - REQ-TASKS-ERRANDS-005
  - REQ-TASKS-ERRANDS-006
  - REQ-TASKS-ERRANDS-007
acceptance_criteria:
  - AC-TASKS-ERRANDS-005.1
  - AC-TASKS-ERRANDS-005.2
  - AC-TASKS-ERRANDS-006.1
  - AC-TASKS-ERRANDS-006.2
  - AC-TASKS-ERRANDS-006.3
  - AC-TASKS-ERRANDS-006.4
  - AC-TASKS-ERRANDS-007.1
  - AC-TASKS-ERRANDS-007.2
system_design:
  - ../../specs/tasks/system-design/errands.md
---

# Task 03: Inspect and cancel from desktop and phone parent entries

## Summary

Render the admission anchor and terminal report in the originating conversation, with on-demand worker output and cancellation. Share state and business logic, while keeping the phone detail a focused full-height flow.

## In scope

- Authenticated user detail/output/cancel endpoints and bounded reconnect events, calling the same service as parent tools. User task authorization is distinct from origin-only agent authority.
- Errand API client/domain hook, bounded page cache and state; visible-anchor batch hydration only. Fence late replies by parent/incarnation and clear caches on denied access.
- Parent entry renderer, desktop side detail and phone full-height detail with Back, one scroll owner and safe-area-aware actions; skeleton, no-output, blocked, unavailable-return, failed-page and stop-unconfirmed states.
- i18next copy in all supported locales and public user documentation through `/docs-maintainer`; explain shared edits and terminal blockers without exposing runtime implementation details in the product UI.
- Extend the existing E2E fixture with real worker output and controlled stop-contact loss, plus desktop/mobile outcomes and geometry checks.

- Extend the existing agent task reference tests. Give the referenced task a different total from the source task, including errands from two sessions and a replayed start. Check singular and plural labels, absent and zero counts, and that hover/focus uses loaded data. On mobile verify the total after direct navigation.

## Out of scope

Manual Start button, worker reply box, new task/session tabs, new global dashboard, inline raw transcript hydration, or duplicate desktop/mobile domain logic.

## Acceptance

1. `errands.spec.ts` opens a running entry, inspects paged output and effective profile, sees a concise success/blocked report and separate return state, and cancels an active writer without losing parent/sibling work. Loading, empty, retry/denial and stop-unconfirmed states give the intended actions; no worker tool output appears in ordinary messages.
2. `mobile-errands.spec.ts` proves the same outcome through tap-to-detail, Back and focus restoration. Assert dynamic viewport containment, one output scroll region, bottom safe area, no horizontal document overflow and at least 44 px action targets; also exercise a narrow fine-pointer viewport and the surrounding breakpoint.
3. Public endpoints deny a sibling agent/foreign task and allow a task-authorized user. Reconnect/rescope cannot expose cached foreign output. The hook requests only visible summaries and current output pages, and Back/close preserve parent reading position.

## ASCII UI preview

Use [UI-01 and UI-02 in the combined plan](plan.md#ascii-ui-preview). Excerpts below retain their labels and AC-TASKS-ERRANDS-006.1-.3 mapping.

```text
UI-01 Desktop
Parent entry                         | Detail header                 [Close]
Name | Profile | Running             | Brief | Profile | Return pending
[Inspect] [Cancel]                   | Output (paged scroll region)
...parent conversation...            | Partial edits may remain      [Cancel]

UI-02 Phone
[Back]                  Errand
Name | Profile | Stop unconfirmed
Return pending
-------------------------------
Brief, evidence, paged output
Reason and known touched files
-------------------------------
[Retry stop]        safe area
```

Desktop retains parent context; phone uses a dedicated full-height surface rather than a widened drawer. Fixed header/footer and a single output scroll region are structural; spacing and English placeholder copy are illustrative. Follow `task-layout.tsx` mobile composition and task-switcher focus/header conventions with shared view-model state. Cancel disappears after confirmed terminal state; blocked has a decision but no reply control.

UI-03 · Agent task reference, desktop hover or keyboard focus (AC-TASKS-ERRANDS-006.4). On a phone, tap the reference once to see the count in the destination task details.

```text
Post-deploy log summary
[In progress]  [1 session]  [2 errands]
```

## Verification

Bootstrap the fresh worktree once before any package command. Managed E2E builds production assets; the mobile run reuses the desktop run's unchanged build, so do not edit source between them.

```bash
(cd apps && pnpm install --frozen-lockfile)
(cd apps/backend && go test -trimpath -race ./internal/errands/... ./internal/backendapp -run 'TestErrand(UserAPI|Authorization|Paging)' -count=1)
(cd apps/web && pnpm exec vitest run hooks/use-errands.test.ts)
(cd apps/web && pnpm run typecheck)
(cd apps/web && pnpm run i18n:check)
(cd apps/web && pnpm e2e:run --project chromium tests/chat/errands.spec.ts tests/chat/agent-task-references.spec.ts)
(cd apps/web && pnpm e2e:run --no-build --project mobile-chrome tests/chat/mobile-errands.spec.ts tests/chat/mobile-agent-task-references.spec.ts)
git diff --check
```

At the slice gate, run Oxlint with the explicit changed TS/TSX path list and format those paths once; record the exact command in Results. Use `/mobile-parity` and `/e2e` guidance, capture actual desktop/phone states for the user, and inspect them against these structures. Do not count visibility-only assertions as successful cancellation or output paging.

## Files likely touched

- New `apps/web/{hooks/use-errands.ts,hooks/use-errands.test.ts,lib/api/domains/errands-api.ts}`; confirm API domain placement before editing.
- `apps/web/components/task/chat/` message types/rendering and new errand entry/detail components; `apps/web/lib/state/` bounded errand slice and WS handler only where state sharing needs it.
- `apps/web/components/task/{task-layout.tsx,mobile/}` for responsive detail placement, existing `@kandev/ui` primitives and `useResponsiveBreakpoint`.
- `apps/web/src/locales/*/task.json` and generated shared API types as required.
- New `apps/web/e2e/tests/chat/{errands.spec.ts,mobile-errands.spec.ts}` and existing API/worker fixtures.
- `apps/backend/internal/errands/handlers/`, backend route/WS registration and bounded projection; `docs/public/` appropriate task/agent workflow guide.

## Dependencies and inputs

**03a, first contributor interaction.** Start after the Task 01 live proof. Own the authorized user detail/output/cancel API, the compact parent entry, desktop and phone navigation, paged output, basic execution state and report. Include the UI-03 task-reference count in this handoff. Exercise inspect, cancel and original-session return from the ordinary UI. Record a real brief, concurrent parent work, returned finding, decision it informed and how a reviewer can try it. Hand the local commit and evidence to the parent for integration. Keep this work order in progress.

**03b, recovery states and accessibility.** Start after Task 02 lands on the integrated branch. Own reconnect and rescope behavior, uncertain stop/return and failure presentation, and the remaining keyboard, viewport, focus and access-denial cases. Use the existing 03a components and service. Route defects in their original behavior to the 03a owner. Record integrated desktop and phone evidence before completing this order.

Both handoffs use the owning requirement and design sections on desktop and phone, authorization and bounded reads, the mobile-parity references, scoped chat guidance, localization and the nearest shipped mobile surfaces.

## Risks

Ordinary chat grouping must recognize `errand_ref` without adding it to provider history. A drawer that merely fills the screen is not evidence of intentional phone navigation. Localized long copy and stop-unconfirmed reasons must not displace primary actions.

## Parallelism

`sequential`

## Results

Pending. Record scenario counts and command exit results, actual screenshots/geometry, targeted locale checks and any structural difference from UI-01/UI-02. No rendered UI has been implemented or verified during the design turn.
