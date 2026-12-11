---
id: "03-parent-entry"
title: "Inspect and cancel from desktop and phone parent entries"
status: done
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

### 03a · First contributor interaction

Implemented on `feature/make-errands-usable-zir` from integrated WO01 review base `a686e440f776ed056d63d9433e03432e9937919b`. Task-authorized reads and Cancel use the existing task scope and runtime cancellation operation. The private output adapter returns one bounded page at a time. The admission anchor is durable, and continuation prompts omit it. The authorized task overview carries an optional retained errand total, updated in the admission transaction. The Office priority rebuild preserves that projection.

**Desktop and phone.** The scoped Chromium run passed four desktop and two Pixel 5 cases. The desktop conversation stayed visible while detail showed a second output page. Phone detail matched the dynamic viewport height, kept output in one scroll region, had no document horizontal overflow, and exposed a Cancel target of at least 44 CSS pixels. Back returned focus to Inspect in the original conversation. Reference hover and focus used the loaded destination's two-errand total, and one phone tap exposed that same total on the destination. Browser fixtures checked persisted cancellation intent in an in-flight allocation. The independent provider run checked confirmed writer stop. Screenshots are in the task's `evidence/03a/playwright-desktop-final/` and `evidence/03a/playwright-phone-final/` directories.

**Contributor brief.** On disposable Linux Host Worktree data, ask the parent to start **Trace the retry failure** with `retry.log` assigned, then review `retry-handler.go` while the worker examines the log. During the first live Codex ACP run, the parent recorded that the handler takes its attempt budget from the caller. The worker's fixture observed that parent note before returning `retry.log:2` for trace 42, attempt two, HTTP 503, with `retry budget exhausted`. The fixture proposed comparing the caller's retry budget with the two observed attempts before changing the handler. Desktop and phone both displayed the returned evidence in origin `2aebe4e9-039a-46cc-b5e1-b090b677b4f3` with canonical message `f84859fe-7930-412d-ac4f-0698ec364f14` and admission `0661dffe-d8e3-4679-b87e-18d8f5dfcf6d`.

**Real cancellation.** In a fresh disposable fixture, start **Observe retry writer**, inspect it, and choose **Cancel errand** while the finite writer runs. The phone showed **Cancelled**, Back returned to the parent, and the writer remained at 34 bytes one second after confirmed stop. Origin `752d8650-37ef-47ba-af3c-f3c4bbce1e29` received canonical message `cc9808ed-959d-46e6-8d27-eb05e9f52d36` and admission `ed1574a8-d92f-4428-b361-6216d6820a5d`. The Cancel-only replay passed in 49.14 seconds. The first combined run returned the successful trace and captured it in both views before the validation process received SIGTERM ahead of the Cancel request.

To repeat from a built candidate, point the live fixture at the production binaries, the web bundle and the qualified Codex ACP executable. The fixture creates the disposable task, keeps the parent's handler review alongside the worker run, and asks the original parent to retrieve the report using `get_errand_kandev` and record its next decision. It opens the report and cancels independent running writers through the ordinary desktop and phone conversation surfaces.

```bash
repo_root_03a=$(git rev-parse --show-toplevel)
cd "$repo_root_03a/apps/backend"
flock /tmp/kandev-errands-mvp-verify.lock env GOMAXPROCS=2 GOMEMLIMIT=2GiB GOFLAGS=-p=1 \
  KANDEV_TEST_PINNED_CODEX_ACP=/path/to/qualified/codex-acp \
  KANDEV_TEST_ERRAND_BIN_DIR="$repo_root_03a/apps/backend/bin" \
  KANDEV_TEST_ERRAND_WEB_DIST="$repo_root_03a/apps/web/dist" \
  KANDEV_TEST_ERRAND_EVIDENCE="$repo_root_03a/../evidence/03a/try-it" \
  go test -trimpath -tags fts5 ./internal/backendapp -run '^TestErrandContributorProvider$' -count=1 -timeout=10m -v
```

Append `/^trace$`, `/^cancel$/^desktop$` or `/^cancel$/^phone$` to the Go test filter to repeat one scenario. The provider and browser logs, scoped runner configuration and live screenshots are in the task's `evidence/03a/` directory. The standard runner approached the memory cap while compiling the unrelated Send Now fixture. The scoped runner kept the repository's Chromium projects and checked freshness of the candidate binaries used by these specs. The live captures also exposed fragmented provider text. Adjacent text chunks now render together within each output page.

**Verification receipt.** The final builds passed typecheck, 12 Vitest cases, changed-file Oxlint, all supported locale checks, production Vite compilation and the four desktop plus two phone browser cases. Race checks passed for errands, backend wiring, lifecycle and the Office migration. SQLite and PostgreSQL errand-store conformance and SQL guard passed. The focused Office test reproduced the missing count before the rebuild was corrected and then passed with the original count. The task's `evidence/03a/verify-backend.sh` and `evidence/03a/verify-web.sh` record the exact serialized commands, with results in `backend-final.log` and `web-final.log`. Public docs validation and whitespace checks passed. After extracting the new-reservation write, `verify-final-reservation.sh` repeated the backend checks, rebuilt the candidate and reran all six browser cases. Final results are in `backend-reservation-final.log` and `reservation-final.log`.

**03a review verification.** The fix pass denied private errand operations for retained tasks whose workspace was removed, preserved permission titles in output, displayed the pinned profile ID when its label was unavailable, and moved each newly selected output page into view. The rebuilt candidate passed the same six Chromium cases, backend race and SQLite/PostgreSQL conformance, typecheck, 12 Vitest cases, changed-file lint and the SQL guard. The live desktop and phone cancellation runs displayed a cancellation report after closing detail and held the writers at 36 and 32 bytes respectively. The exact suite is in `evidence/03a/verify-review.sh`, with outputs in `review-verification.log`, `review-backend-final.log` and `review-live.log`.

**Parent decision.** The first review trace created the canonical report but timed out waiting for a decision based on automatic delivery alone. The repeat passed in 67.70 seconds after the original parent explicitly retrieved its report. The worker found `retry.log:2`, HTTP 503 at attempt two, while the parent reviewed how the handler receives its budget. In `parent-decision.txt`, the parent chose to inspect the caller's attempt-budget configuration and how it is passed to the handler. Both layouts showed canonical report `dea9125d-2541-48e4-b41b-da3b72dea569` in origin `a6a7b2ae-df7a-4b17-b617-c266a57d1c55`, with one admission `e756d839-f9a3-4649-92d1-43d5e6d33d51`. The retry uses the trace-only filter above, with the exact command and outcome saved in `evidence/03a/review-trace-retry.sh` and `review-live-trace.log`. Captures are in `evidence/03a/review-live/`.

### 03b · Recovery and accessibility

Verified on `feature/finish-errand-recove-szc` from accepted parent integration `e8de1e291c382913391ed381fed7798d991545cf`. The branch contained the original plan `68573ca360`, sequencing `77f572ab9f`, the [03a first-contributor handoff](#03a--first-contributor-interaction) reviewed at `2e90081f89` and integrated at `40fb65455e`, and the [02 recovery handoff](task-02-recovery-and-return.md#results) reviewed through `5a2899ba69`. Reconnect and bounded output retry landed in `f2b7116847`. Recovery presentation and browser coverage landed in `fabec3a3f8`.

**Recovery and authorization.** An authorized user reopened the selected output cursor after the real backend restarted. The browser discarded the displayed output while disconnected and fetched the same committed cursor after task authorization. A second restart with foreign errand scope returned the production API's 404 and cleared the detail and its actions. Go race checks passed user read/write authorization, sibling agent and foreign task denial, workspace cleanup denial, bounded page reads, retained attempt recovery, unavailable-origin retirement and uncertain dispatch. The live Codex ACP fixture passed in 64.19 seconds. It restarted the backend, preserved one original attempt, execution, submission and stream, and observed one report in both the online and reconnecting parent tabs. The provider receipt was `c44bdef9-bbbc-4a39-a97e-61a4800ae89d`.

**Desktop and phone.** Chromium passed six cases in 53.0 seconds, including all three existing reference cases. Desktop at 1280 × 720 preserved the parent conversation, recovered from a failed second-page request, and kept the stop reason and Retry stop in view when worker output resumed. Keyboard focus entered the Close control and Escape returned it to Inspect. A fine pointer at 767 × 720 used the full-height view, and 768 × 720 used the side pane. Mobile Chrome passed three cases in 19.9 seconds on the 393 × 727 Pixel 5 viewport. The full-height detail had one scroll owner, no horizontal document overflow, 34 px of simulated bottom safe-area clearance, and action targets at least 44 CSS px. After the backend restarted, Retry stop and the original-worker verification reason stayed visible beside the retained output. Back restored focus. The integrated return worker retired a pending return for an obsolete origin, and the Portuguese view displayed the unavailable-return explanation, blocker, evidence, touched path and requested decision. The existing app-wide reload banner appeared after process restart while the errand details reauthorized in place.

**Verification receipt.** Focused Vitest first reproduced four failures in cache/rescope behavior. Final Vitest passed 18 cases. Browser RED reproduced inactive desktop focus, the missing Portuguese return reason, and a stop reason outside the viewport after cursor resume. Typecheck, changed-file Oxlint, i18n checks for all six shipped translations and pseudo, production Vite, Go race checks, 63 public-doc validator tests, and whitespace checks passed. Screenshots, logs, the precise command wrappers, and normal commit hook output are under the task's `evidence/03b/` directory. The scope wrapper uses the shared `/tmp/kandev-errands-mvp-verify.lock`, a 6 GiB memory cap, zero swap and a two-CPU quota. The Vite baseline was terminated under the initial 4 GiB scope. The 6 GiB limit and two Rayon threads passed. The browser gate reused the scoped setup from 03a, with standard Playwright projects, one worker, WS accounting and artifact freshness checks.

```bash
(cd apps && pnpm install --frozen-lockfile)
bash ../evidence/03b/verify-scope.sh bash -c 'set -e; make -C apps/backend build-kandev build-agentctl build-mock-agent; cd apps/web; pnpm run build:e2e'
(cd apps/web && bash ../../../evidence/03b/verify-scope.sh pnpm run build:e2e)
bash ../evidence/03b/verify-scope.sh bash ../evidence/03b/verify-web.sh
bash ../evidence/03b/verify-scope.sh bash ../evidence/03b/verify-backend.sh
bash ../evidence/03b/verify-scope.sh bash ../evidence/03b/verify-live.sh
bash ../evidence/03b/verify-scope.sh bash ../evidence/03b/verify-browser.sh chromium
bash ../evidence/03b/verify-scope.sh bash ../evidence/03b/verify-browser.sh mobile-chrome
node --test scripts/validate-public-docs.test.mjs
node scripts/validate-public-docs.mjs
git diff --check
```

**03b review.** Independent Standards and Spec reviews covered `e8de1e291c..9cde31065d` on `feature/finish-errand-recove-szc`. The bounded fix clears the visible summary batch and aborts its in-flight request after a detail or output denial. A batch that denies the selected errand also clears its open report, retained page and cursor. The desktop pane moves focus to Close when recovery removes the focused detail control, so Escape still returns focus to Inspect. Chromium reproduced all three defects before the fix. The guarded tests also checked that Close and Back preserve the position of an entry midway through a scrollable parent transcript.

The rebuilt web candidate passed 19 Vitest cases, typecheck, changed-file Oxlint, i18n checks, Chromium 8/8 at 1280 × 720 including the 767/768 px boundary case, and Pixel 5 3/3 at 393 × 727. The phone recovery checks retained the 34 px bottom inset and minimum 44 px action targets. Browser tests reused the backend binaries and scoped preflight from the original 03b run. The Go and live Codex ACP results above come from that original handoff. Review logs, screenshots and normal commit hook output are under `evidence/03b/review/` in the task workspace.

```bash
bash ../evidence/03b/verify-scope.sh bash ../evidence/03b/verify-web.sh
(cd apps/web && bash ../../../evidence/03b/verify-scope.sh pnpm run build:e2e)
bash ../evidence/03b/verify-scope.sh bash ../evidence/03b/verify-browser.sh chromium --output ../../../evidence/03b/review/chromium
bash ../evidence/03b/verify-scope.sh bash ../evidence/03b/verify-browser.sh mobile-chrome --output ../../../evidence/03b/review/mobile-chrome
node scripts/validate-public-docs.mjs
python3 scripts/list-docs.py validate
git diff --check
```

### 03b follow-up · Initial detail loading

Closed the 03a loading discrepancy from `34e640491b`. The desktop side pane and phone detail share the existing `@kandev/ui` skeleton primitive. The loading layout uses the detail header and scroll region, with space for two rows of metadata. The translated `role="status"` remains available to assistive technology. Reconnect and access denial retain their own messages.

Playwright held the first real detail request in Chromium at 1280 × 720 and on Pixel 5 at 393 × 727. Both cases reproduced the missing skeleton on the accepted base, then verified the skeleton disappears and the scroll region starts at the same position after release. Desktop checked the English loading status and first worker output. Phone checked the Portuguese loading status and the blocked report. Chromium also passed the existing reconnect and access-denial case. The three checks ran serially against a fresh production web bundle and the retained backend binaries using the scoped artifact preflight.

Logs, screenshots and normal hook output are under `evidence/03b/loading-skeleton/` in the task workspace. Web typecheck, changed-file Oxlint, i18n checks and whitespace checks passed.

```bash
(cd apps/web && bash ../../../evidence/03b/verify-scope.sh pnpm run build:e2e)
bash ../evidence/03b/verify-scope.sh bash -c 'cd apps/web && KANDEV_E2E_WS_ASSERT=1 pnpm exec playwright test --config ../../../evidence/03b/scoped-playwright.config.ts --project chromium --project mobile-chrome --workers=1 --retries=0 --output ../../../evidence/03b/loading-skeleton/final tests/chat/errands.spec.ts tests/chat/mobile-errands.spec.ts --grep "inspect paged errand output|inspect a blocked report|reauthorize the selected worker page"'
git diff --check
```

Delivery is local. Parent integration and the separate scaling work order follow this handoff.

### 03b follow-up review · Loading layout stability

Fresh Standards and Spec reviews covered `34e640491b...bb151b80d9` on `feature/finish-errand-recove-szc`. The local parent branch integrated that exact follow-up in `6a2d3eeca8`. Both reviews found that the original fixture wrapped metadata to two lines and missed the loading-to-ready shift when it fits on one line. Chromium at 1600 × 720 reproduced the scroll region moving from y=185 to y=165. The bounded fix gives the loading and loaded headings the same minimum height while letting longer text wrap. The two browser cases now share the loading check and wait for finite animations before sampling geometry.

Review evidence is under `evidence/03b/loading-skeleton/` in the task workspace. `review-red.log` contains the failing geometry assertion. The original [03a handoff](#03a--first-contributor-interaction) and [03b recovery handoff](#03b--recovery-and-accessibility) record the backend, live-provider, authorization and focus verification.

After rebuilding the web bundle, Chromium passed 8/8 and Pixel 5 passed 3/3 in sequence against the retained backend artifacts. The scroll start stayed steady in the compact English case at 1600 × 720 and the wrapped Portuguese case at 393 × 727. The suite also rechecked the 767/768 px boundary, authorized reconnect and denial, keyboard focus, and phone Back with a 34 px bottom inset and minimum 44 px action targets. Vitest passed 7/7. Typecheck, changed-file Oxlint, i18n, documentation and whitespace checks passed. `review-fix-*.log` contains the verification and commit hook receipts.

```bash
cd apps/web
review_evidence=../../../evidence/03b/loading-skeleton
bash "$review_evidence/../verify-scope.sh" bash -c 'pnpm exec prettier --write components/task/chat/errands/errand-detail.tsx e2e/tests/chat/errand-fixture.ts e2e/tests/chat/errands.spec.ts e2e/tests/chat/mobile-errands.spec.ts && pnpm exec oxlint -c oxlint.config.mjs --deny-warnings components/task/chat/errands/errand-detail.tsx e2e/tests/chat/errand-fixture.ts e2e/tests/chat/errands.spec.ts e2e/tests/chat/mobile-errands.spec.ts && pnpm exec vitest run hooks/use-errands.test.ts && pnpm run typecheck && pnpm run i18n:check'
bash "$review_evidence/../verify-scope.sh" pnpm run build:e2e
bash "$review_evidence/../verify-scope.sh" bash "$review_evidence/../verify-browser.sh" chromium --output "$review_evidence/review-fix-chromium"
bash "$review_evidence/../verify-scope.sh" bash "$review_evidence/../verify-browser.sh" mobile-chrome --output "$review_evidence/review-fix-mobile"
cd ../..
node scripts/validate-public-docs.mjs
python3 scripts/list-docs.py validate
git diff --check
```
