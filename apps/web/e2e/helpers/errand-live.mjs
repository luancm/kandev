import { mkdir } from "node:fs/promises";
import { join } from "node:path";
import { chromium, devices, expect } from "@playwright/test";

const [url, action, name, evidence, cancelLayout] = process.argv.slice(2);
await mkdir(evidence, { recursive: true });
const browser = await chromium.launch();
try {
  const layouts = action === "inspect" ? ["desktop", "phone"] : [cancelLayout];
  for (const layout of layouts) {
    const page = await browser.newPage(
      layout === "phone" ? devices["Pixel 5"] : { viewport: { width: 1440, height: 900 } },
    );
    try {
      await page.goto(url);
      const entry = page.getByTestId("errand-entry").filter({ hasText: name });
      const inspect = entry.getByRole("button", { name: "Inspect", exact: true });
      await expect(inspect).toBeVisible({ timeout: 20_000 });
      await inspect.click();
      const detail = page.getByTestId(`errand-${layout}-detail`);
      await expect(detail).toContainText("gpt-6.1-sol");
      if (action === "cancel") {
        const cancel = detail.getByTestId("errand-cancel");
        if (layout === "phone") await cancel.tap();
        else await cancel.click();
        await expect(detail).toContainText("Cancelled", { timeout: 30_000 });
      } else {
        await expect(detail.getByTestId("errand-report")).toContainText("retry budget exhausted");
        await expect(detail.getByText("Worker output", { exact: true })).toBeVisible();
        await expect(detail.locator("pre").first()).toBeVisible({ timeout: 10_000 });
      }
      await page.screenshot({ path: join(evidence, `${action}-${layout}.png`) });
      await detail
        .getByRole("button", { name: layout === "phone" ? "Back" : "Close", exact: true })
        .click();
      await expect(inspect).toBeVisible();
      expect(new URL(page.url()).pathname).toBe(new URL(url).pathname);
      if (action === "inspect") {
        await expect(page.getByTestId("errand-report")).toContainText("retry budget exhausted");
      } else {
        await expect(page.getByTestId("errand-report")).toContainText("Partial edits may remain");
      }
      process.stdout.write(`${action} ${layout}: original conversation ${url}\n`);
    } finally {
      await page.close();
    }
  }
} finally {
  await browser.close();
}
