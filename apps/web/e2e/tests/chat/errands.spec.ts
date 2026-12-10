import { test, expect } from "../../fixtures/test-base";
import { makeErrandTask, outputMarker } from "./errand-fixture";

// @covers AC-TASKS-ERRANDS-006.1
// @covers AC-TASKS-ERRANDS-006.2
test("inspect paged errand output and request cancellation from the parent conversation", async ({
  apiClient,
  seedData,
  backend,
  testPage,
}, testInfo) => {
  const { task, id, cleanup } = await makeErrandTask(apiClient, seedData, backend);
  try {
    await testPage.goto(`/t/${task.id}`);
    const entry = testPage.getByTestId("errand-entry");
    await expect(entry).toContainText("fixture-model");
    await expect(testPage.getByText(outputMarker, { exact: true })).toHaveCount(0);
    await entry.getByRole("button", { name: "Inspect" }).click();
    const detail = testPage.getByTestId("errand-desktop-detail");
    await expect(detail).toContainText("Worker observation 1");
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
    await expect(testPage).toHaveURL(new RegExp(`/t/${task.id}(?:\\?|$)`));
  } finally {
    cleanup();
  }
});
