import { createRequire } from "node:module";
import { resolve } from "node:path";
import { createInterface } from "node:readline";

const require = createRequire(resolve("package.json"));
const { chromium, expect } = require("@playwright/test");
const browser = await chromium.launch();
const input = createInterface({ input: process.stdin });
try {
  const tabs = await Promise.all([browser.newPage(), browser.newPage()]);
  const report = (page) => page.getByTestId("errand-report").filter({ hasText: "476" });
  await Promise.all(tabs.map(async (page) => {
    await page.goto(process.argv[2]);
    await expect(page.getByTestId("user-message-bubble").first()).toBeVisible({ timeout: 30000 });
  }));
  console.log("ready");
  for await (const action of input) {
    if (action === "entry") {
      for (const page of tabs) {
        await expect(page.getByTestId("errand-entry").filter({ hasText: "Retained worker" })).toHaveCount(1);
      }
      await tabs[1].context().setOffline(true);
    } else if (action === "report") {
      await expect(report(tabs[0])).toHaveCount(1, { timeout: 30000 });
      await tabs[1].context().setOffline(false);
      await expect(report(tabs[1])).toHaveCount(1, { timeout: 30000 });
    } else {
      throw new Error("unexpected browser fixture action");
    }
    console.log(action);
  }
} finally {
  await browser.close();
}
