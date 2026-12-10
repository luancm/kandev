import { test, expect } from "../../fixtures/test-base";
import { makeErrandTask, outputMarker } from "./errand-fixture";

// @covers AC-TASKS-ERRANDS-006.1
// @covers AC-TASKS-ERRANDS-006.3
test("inspect errand pages and return to the same conversation on a phone", async ({
  apiClient,
  seedData,
  backend,
  testPage,
}, testInfo) => {
  const { task, id, cleanup } = await makeErrandTask(apiClient, seedData, backend);
  try {
    await testPage.goto(`/t/${task.id}`);
    await expect(testPage.getByTestId("mobile-task-errand-count")).toHaveText("1 errand");
    const inspect = testPage.getByTestId("errand-entry").getByRole("button", { name: "Inspect" });
    await inspect.tap();
    const detail = testPage.getByTestId("errand-phone-detail");
    await expect(detail).toContainText("Worker observation 1");
    await expect(detail.getByTestId("errand-detail-scroll")).toHaveCSS("overflow-y", "auto");
    await expect(detail.getByText(outputMarker, { exact: true })).toHaveCount(0);
    await detail.getByRole("button", { name: "Load more" }).tap();
    await expect(detail.getByText(outputMarker, { exact: true })).toBeInViewport();
    const cancel = detail.getByTestId("errand-cancel");
    expect((await cancel.boundingBox())?.height).toBeGreaterThanOrEqual(44);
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
    await detail.getByRole("button", { name: "Back", exact: true }).tap();
    await expect(detail).toHaveCount(0);
    await expect(inspect).toBeFocused();
    await expect(testPage).toHaveURL(new RegExp(`/t/${task.id}(?:\\?|$)`));
  } finally {
    cleanup();
  }
});
