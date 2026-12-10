import pt from "../../../src/locales/pt-pt/task.json";
import common from "../../../src/locales/pt-pt/common.json";
import { test, expect } from "../../fixtures/test-base";
import {
  blockedReport,
  errandReadingPosition,
  holdInitialErrandDetail,
  makeErrandTask,
  outputMarker,
  retainBlockedReport,
} from "./errand-fixture";

// @covers AC-TASKS-ERRANDS-006.1
// @covers AC-TASKS-ERRANDS-006.3
test("inspect errand pages and return to the same conversation on a phone", async ({
  apiClient,
  seedData,
  backend,
  testPage,
}, testInfo) => {
  const { task, id, cleanup } = await makeErrandTask(apiClient, seedData, backend, true);
  try {
    const cdp = await testPage.context().newCDPSession(testPage);
    await cdp.send("Emulation.setSafeAreaInsetsOverride", { insets: { bottom: 34 } });
    await testPage.goto(`/t/${task.id}`);
    await expect(testPage.getByTestId("mobile-task-errand-count")).toHaveText("1 errand");
    const entry = testPage.getByTestId("errand-entry");
    await entry.evaluate((element) => element.scrollIntoView({ block: "center" }));
    await expect(entry).toContainText("fixture-model");
    const beforeInspect = await errandReadingPosition(entry);
    expect(beforeInspect.scrollTop).toBeGreaterThan(0);
    expect(beforeInspect.remaining).toBeGreaterThan(0);
    const inspect = entry.getByRole("button", { name: "Inspect" });
    await inspect.tap();
    const detail = testPage.getByTestId("errand-phone-detail");
    await expect(detail).toContainText("Worker observation 1");
    await expect(detail.getByTestId("errand-detail-scroll")).toHaveCSS("overflow-y", "auto");
    await expect(detail.getByText(outputMarker, { exact: true })).toHaveCount(0);
    await detail.getByRole("button", { name: "Load more" }).tap();
    await expect(detail.getByText(outputMarker, { exact: true })).toBeInViewport();
    const cancel = detail.getByTestId("errand-cancel");
    const action = await cancel.boundingBox();
    expect(action?.height).toBeGreaterThanOrEqual(44);
    expect(action?.width).toBeGreaterThanOrEqual(44);
    await expect(detail.locator("footer")).toHaveCSS("padding-bottom", "34px");
    await expect(detail.locator("footer")).toBeInViewport({ ratio: 1 });
    const scrollers = await detail.evaluate((surface) =>
      [...surface.querySelectorAll<HTMLElement>("*")]
        .filter((node) => /auto|scroll/.test(getComputedStyle(node).overflowY))
        .map((node) => node.dataset.testid),
    );
    expect(scrollers).toEqual(["errand-detail-scroll"]);
    const dimensions = await testPage.evaluate(() => ({
      width: innerWidth,
      height: innerHeight,
      scrollWidth: document.documentElement.scrollWidth,
    }));
    expect((await detail.boundingBox())?.height).toBeCloseTo(dimensions.height, 0);
    expect(dimensions.scrollWidth).toBe(dimensions.width);
    await testPage.screenshot({ path: testInfo.outputPath("errand-phone.png") });
    const mutation = testPage.waitForResponse(
      (response) =>
        response.url().endsWith(`/errands/${id}/cancel`) && response.request().method() === "POST",
    );
    await cancel.tap();
    expect(await (await mutation).json()).toMatchObject({ errand_id: id, state: "stopping" });
    await expect(detail).toContainText("Stopping");

    await backend.restart();
    const retryStop = detail.getByRole("button", { name: "Retry stop", exact: true });
    await expect(retryStop).toBeInViewport({ ratio: 1 });
    const retryTarget = await retryStop.boundingBox();
    expect(retryTarget?.height).toBeGreaterThanOrEqual(44);
    expect(retryTarget?.width).toBeGreaterThanOrEqual(44);
    await expect(detail.locator("footer")).toHaveCSS("padding-bottom", "34px");
    await expect(detail.locator("footer").getByRole("status")).toBeInViewport();
    await testPage.screenshot({ path: testInfo.outputPath("errand-phone-recovery.png") });

    await detail.getByRole("button", { name: "Back", exact: true }).tap();
    await expect(detail).toHaveCount(0);
    await expect(inspect).toBeFocused();
    await expect
      .poll(async () =>
        Math.abs((await errandReadingPosition(entry)).offset - beforeInspect.offset),
      )
      .toBeLessThan(3);
    await expect(testPage).toHaveURL(new RegExp(`/t/${task.id}(?:\\?|$)`));
  } finally {
    cleanup();
  }
});

// @covers AC-TASKS-ERRANDS-006.2, AC-TASKS-ERRANDS-006.3
test("inspect a blocked report when its return is unavailable", async ({
  apiClient,
  seedData,
  backend,
  testPage,
}, testInfo) => {
  const { task, id, cleanup } = await makeErrandTask(apiClient, seedData, backend);
  const firstRead = await holdInitialErrandDetail(testPage, task.id, id);
  try {
    retainBlockedReport(backend, id);
    await testPage
      .context()
      .addCookies([{ name: "kandev_locale", value: "pt-pt", url: backend.baseUrl }]);
    await testPage.goto(`/t/${task.id}`);
    await expect(testPage.locator("html")).toHaveAttribute("lang", "pt-pt");
    const entry = testPage.getByTestId("errand-entry");
    const inspect = entry.getByRole("button", { name: pt.errandInspect, exact: true });
    await inspect.tap();
    const detail = testPage.getByTestId("errand-phone-detail");
    await firstRead.requested;
    await expect(detail.getByRole("status")).toHaveText(pt.loading);
    const scroll = detail.getByTestId("errand-detail-scroll");
    const skeleton = scroll.locator('[data-slot="skeleton"]').first();
    await expect(skeleton).toBeInViewport();
    await testPage.screenshot({
      path: testInfo.outputPath("errand-phone-loading-pt.png"),
      animations: "disabled",
    });
    const loadingTop = (await scroll.boundingBox())!.y;
    firstRead.release();
    await expect(detail).toContainText(pt.errandState_blocked);
    await expect(skeleton).toHaveCount(0);
    expect((await scroll.boundingBox())!.y).toBeCloseTo(loadingTop, 0);
    await expect(detail).toContainText(pt.errandReturn_unavailable);
    await expect(detail).toContainText("A sessão de origem já não pode receber o relatório.");
    await expect(detail).toContainText(blockedReport.summary);
    await expect(detail).toContainText(blockedReport.evidence[0]);
    await expect(detail).toContainText(blockedReport.touched_paths[0]);
    await expect(detail).toContainText(blockedReport.decision_needed);
    await expect(detail.getByRole("textbox")).toHaveCount(0);
    await expect(detail.getByTestId("errand-cancel")).toHaveCount(0);
    await testPage.screenshot({ path: testInfo.outputPath("errand-phone-blocked-pt.png") });
    const back = detail.getByRole("button", { name: common.back, exact: true });
    expect((await back.boundingBox())?.height).toBeGreaterThanOrEqual(44);
    await back.tap();
    await expect(inspect).toBeFocused();
  } finally {
    firstRead.release();
    cleanup();
  }
});
