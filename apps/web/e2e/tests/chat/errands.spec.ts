import { test, expect } from "../../fixtures/test-base";
import {
  blockedReport,
  errandReadingPosition,
  holdInitialErrandDetail,
  makeErrandTask,
  outputMarker,
  retainBlockedReport,
  revokeErrandScope,
  seedErrand,
} from "./errand-fixture";

// @covers AC-TASKS-ERRANDS-006.1
// @covers AC-TASKS-ERRANDS-006.2
test("inspect paged errand output and request cancellation from the parent conversation", async ({
  apiClient,
  seedData,
  backend,
  testPage,
}, testInfo) => {
  const { task, id, cleanup } = await makeErrandTask(apiClient, seedData, backend, true);
  const firstRead = await holdInitialErrandDetail(testPage, task.id, id);
  try {
    await testPage.goto(`/t/${task.id}`);
    const entry = testPage.getByTestId("errand-entry");
    await entry.evaluate((element) => element.scrollIntoView({ block: "center" }));
    await expect(entry).toContainText("fixture-model");
    const beforeInspect = await errandReadingPosition(entry);
    expect(beforeInspect.scrollTop).toBeGreaterThan(0);
    expect(beforeInspect.remaining).toBeGreaterThan(0);
    await expect(testPage.getByText(outputMarker, { exact: true })).toHaveCount(0);
    await entry.getByRole("button", { name: "Inspect" }).click();
    const detail = testPage.getByTestId("errand-desktop-detail");
    await firstRead.requested;
    await expect(detail.getByRole("status")).toHaveText("Loading...");
    const scroll = detail.getByTestId("errand-detail-scroll");
    const skeleton = scroll.locator('[data-slot="skeleton"]').first();
    await expect(skeleton).toBeInViewport();
    await testPage.screenshot({
      path: testInfo.outputPath("errand-desktop-loading.png"),
      animations: "disabled",
    });
    const loadingTop = (await scroll.boundingBox())!.y;
    firstRead.release();
    await expect(detail).toContainText("Worker observation 1");
    await expect(skeleton).toHaveCount(0);
    expect((await scroll.boundingBox())!.y).toBeCloseTo(loadingTop, 0);
    await expect(
      testPage.getByText("Parent kept reviewing the handler.", { exact: true }),
    ).toBeVisible();
    await expect(detail.getByText(outputMarker, { exact: true })).toHaveCount(0);
    await detail.getByRole("button", { name: "Load more" }).click();
    await expect(detail.getByText(outputMarker, { exact: true })).toBeInViewport();
    await expect(entry).toContainText("codex-acp");
    await testPage.screenshot({ path: testInfo.outputPath("errand-desktop.png") });
    const mutation = testPage.waitForResponse(
      (response) =>
        response.url().endsWith(`/errands/${id}/cancel`) && response.request().method() === "POST",
    );
    await detail.getByTestId("errand-cancel").click();
    const response = await mutation;
    expect(response.ok()).toBe(true);
    expect(await response.json()).toMatchObject({ errand_id: id, state: "stopping" });
    await expect(detail).toContainText("Stopping");
    await detail.getByRole("button", { name: "Close", exact: true }).click();
    await expect(detail).toHaveCount(0);
    await expect(entry.getByRole("button", { name: "Inspect" })).toBeFocused();
    await expect
      .poll(async () =>
        Math.abs((await errandReadingPosition(entry)).offset - beforeInspect.offset),
      )
      .toBeLessThan(3);
    await expect(testPage).toHaveURL(new RegExp(`/t/${task.id}(?:\\?|$)`));
  } finally {
    firstRead.release();
    cleanup();
  }
});

// @covers AC-TASKS-ERRANDS-005.3, AC-TASKS-ERRANDS-006.2, AC-TASKS-ERRANDS-007.1
test("reauthorize the selected worker page across recovery and scope loss", async ({
  apiClient,
  seedData,
  backend,
  testPage,
}, testInfo) => {
  const { task, id, cleanup } = await makeErrandTask(apiClient, seedData, backend);
  const outputPath = `/api/v1/tasks/${task.id}/errands/${id}/output`;
  const detailPath = `/api/v1/tasks/${task.id}/errands/${id}`;
  const context = testPage.context();
  try {
    await testPage.goto(`/t/${task.id}`);
    const inspect = testPage.getByTestId("errand-entry").getByRole("button", { name: "Inspect" });
    await inspect.press("Enter");
    const detail = testPage.getByTestId("errand-desktop-detail");
    await expect(detail.getByRole("button", { name: "Close", exact: true })).toBeFocused();
    const loadMore = detail.getByRole("button", { name: "Load more" });
    await expect(loadMore).toBeEnabled();

    await testPage.route(`**${outputPath}?*after=*`, (route) => route.fulfill({ status: 503 }), {
      times: 1,
    });
    await loadMore.click();
    await expect(detail.getByRole("alert")).toHaveText("Could not load worker output.");
    await expect(detail).toContainText("Worker observation 1");
    const retried = testPage.waitForResponse(
      (response) => new URL(response.url()).pathname === outputPath && response.ok(),
    );
    await detail.getByRole("button", { name: "Retry", exact: true }).click();
    const cursor = new URL((await retried).url()).searchParams.get("after");
    expect(cursor).toBeTruthy();
    await expect(detail.getByText(outputMarker, { exact: true })).toBeInViewport();

    await context.setOffline(true);
    await backend.restart();
    await expect(detail.getByRole("status")).toHaveText("Reconnecting...");
    await expect(detail.getByText(outputMarker, { exact: true })).toHaveCount(0);
    const reloaded = testPage.waitForResponse((response) => {
      const url = new URL(response.url());
      return (
        url.pathname === outputPath && url.searchParams.get("after") === cursor && response.ok()
      );
    });
    await context.setOffline(false);
    expect(await (await reloaded).json()).toMatchObject({
      items: expect.arrayContaining([expect.objectContaining({ text: outputMarker })]),
    });
    await expect(detail).toContainText("Stop unconfirmed");
    await expect(
      detail.getByText(
        /Could not reach the worker|Could not verify the original worker|Could not confirm that the worker/,
      ),
    ).toBeInViewport();
    await expect(detail).toContainText("Partial edits may remain in the checkout.");
    const retryStop = detail.getByRole("button", { name: "Retry stop" });
    const retry = testPage.waitForResponse(
      (response) =>
        response.url().endsWith(`${detailPath}/cancel`) && response.request().method() === "POST",
    );
    await retryStop.click();
    expect(await (await retry).json()).toMatchObject({ errand_id: id, state: "stop_unconfirmed" });
    await testPage.screenshot({ path: testInfo.outputPath("errand-desktop-recovery.png") });

    await retryStop.focus();
    await context.setOffline(true);
    await backend.restart();
    await expect(detail.getByRole("status")).toHaveText("Reconnecting...");
    revokeErrandScope(backend, id);
    const denied = testPage.waitForResponse(
      (response) => response.url().endsWith(detailPath) && response.status() === 404,
    );
    await context.setOffline(false);
    expect(await (await denied).json()).toEqual({ error: "errand unavailable" });
    await expect(detail.getByRole("status")).toHaveText("Errand unavailable.");
    await expect(detail.getByText(outputMarker, { exact: true })).toHaveCount(0);
    await expect(detail.getByRole("button", { name: "Retry stop" })).toHaveCount(0);
    await expect(detail.getByRole("button", { name: "Close", exact: true })).toBeFocused();
    await testPage.keyboard.press("Escape");
    await expect(inspect).toBeFocused();
  } finally {
    await context.setOffline(false);
    cleanup();
  }
});

// @covers AC-TASKS-ERRANDS-006.2, AC-TASKS-ERRANDS-007.1
test("evicts an open settled report when a refreshed batch denies its scope", async ({
  apiClient,
  seedData,
  backend,
  testPage,
}) => {
  const { task, sessionId, id, cleanup } = await makeErrandTask(apiClient, seedData, backend);
  const sibling = seedErrand(backend, task.id, sessionId);
  try {
    retainBlockedReport(backend, id);
    await testPage.goto(`/t/${task.id}`);
    const settled = testPage.getByTestId("errand-entry").filter({ hasText: blockedReport.summary });
    await settled.getByRole("button", { name: "Inspect" }).click();
    const detail = testPage.getByTestId("errand-desktop-detail");
    await expect(detail).toContainText("Return unavailable");
    await expect(detail).toContainText("Worker observation 1");

    revokeErrandScope(backend, id);
    const other = testPage.getByTestId("errand-entry").filter({ hasText: "Running" });
    await other.getByRole("button", { name: "Cancel errand" }).click();
    await expect(
      testPage.getByTestId("errand-entry").getByText("Errand unavailable."),
    ).toBeVisible();
    await expect(detail).toContainText("Errand unavailable.");
    await expect(detail).not.toContainText(blockedReport.summary);
    await expect(detail).not.toContainText("Worker observation 1");
  } finally {
    sibling.cleanup();
    cleanup();
  }
});

// @covers AC-TASKS-ERRANDS-007.1
test("discards the parent summary while revalidating an output denial", async ({
  apiClient,
  seedData,
  backend,
  testPage,
}) => {
  const { task, id, cleanup } = await makeErrandTask(apiClient, seedData, backend);
  const batch = `**/api/v1/tasks/${task.id}/errands?*`;
  const hold = Promise.withResolvers<void>();
  try {
    retainBlockedReport(backend, id);
    await testPage.goto(`/t/${task.id}`);
    const entry = testPage.getByTestId("errand-entry");
    await expect(entry).toContainText("Return unavailable");
    await entry.getByRole("button", { name: "Inspect" }).click();
    const detail = testPage.getByTestId("errand-desktop-detail");
    await expect(detail).toContainText("Worker observation 1");

    await testPage.route(batch, async (route) => {
      await hold.promise;
      await route.continue();
    });
    revokeErrandScope(backend, id);
    await detail.getByRole("button", { name: "Load more" }).click();
    await expect(detail).toContainText("Errand unavailable.");
    await expect(entry).not.toContainText(blockedReport.summary);
  } finally {
    hold.resolve();
    await testPage.unrouteAll({ behavior: "wait" });
    cleanup();
  }
});

// @covers AC-TASKS-ERRANDS-006.3
test("keeps the phone detail at 767 pixels with a mouse and uses the side pane at 768", async ({
  apiClient,
  seedData,
  backend,
  testPage,
}) => {
  const { task, cleanup } = await makeErrandTask(apiClient, seedData, backend);
  try {
    await testPage.setViewportSize({ width: 767, height: 720 });
    await testPage.goto(`/t/${task.id}`);
    expect(await testPage.evaluate(() => matchMedia("(pointer:fine)").matches)).toBe(true);
    const inspect = testPage.getByTestId("errand-entry").getByRole("button", { name: "Inspect" });
    await inspect.press("Enter");
    const phone = testPage.getByTestId("errand-phone-detail");
    const back = phone.getByRole("button", { name: "Back", exact: true });
    await expect(back).toBeFocused();
    await expect
      .poll(() => phone.boundingBox())
      .toMatchObject({ x: 0, y: 0, width: 767, height: 720 });
    expect((await back.boundingBox())?.height).toBeGreaterThanOrEqual(44);
    await back.press("Escape");
    await expect(inspect).toBeFocused();

    await testPage.setViewportSize({ width: 768, height: 720 });
    await inspect.press("Enter");
    const pane = testPage.getByTestId("errand-desktop-detail");
    await expect(pane).toBeVisible();
    await expect(phone).toHaveCount(0);
    await expect(pane.getByRole("button", { name: "Close", exact: true })).toBeFocused();
    expect((await pane.boundingBox())?.width).toBeLessThan(768);
  } finally {
    cleanup();
  }
});
