import { join } from "node:path";
import type { Page } from "@playwright/test";
import type { BackendContext } from "../../fixtures/backend";
import { expect, test } from "../../fixtures/test-base";
import { DatabaseSync } from "../../helpers/node-sqlite";
import { makeErrandTask } from "./errand-fixture";

const oldEntryTime = "2024-01-01T00:00:00Z";
const rowText = "Bounded worker output";
const range = `WITH RECURSIVE seq(n) AS (SELECT 1 WHERE ?>0 UNION ALL SELECT n+1 FROM seq WHERE n<?)`;
const rendered = "errand-history-rendered";
const outputSelector = '[data-testid="errand-desktop-detail"] pre';

function populateHistory(backend: BackendContext, selected: string, completed: number) {
  const db = new DatabaseSync(join(backend.tmpDir, "kandev.db"));
  try {
    db.exec("PRAGMA busy_timeout=5000; BEGIN IMMEDIATE");
    db.prepare(
      `${range}
      INSERT INTO errands
        (id,workspace_id,task_id,session_id,incarnation_id,origin_turn_id,request_id,fingerprint,brief,profile_id,model,state,created_at)
      SELECT ?||n,workspace_id,task_id,session_id,incarnation_id,origin_turn_id,?||n,fingerprint,brief,profile_id,model,'succeeded',?
      FROM seq CROSS JOIN errands WHERE id=?`,
    ).run(completed, completed, selected, selected, oldEntryTime, selected);
    db.prepare(
      `${range}
      INSERT INTO errand_attempts
        (id,errand_id,token,phase,environment_id,owner_id,generation,workspace_path,selection,execution_id,submission_id,stream_id)
      SELECT ?||n,?||n,?||n,'settled',environment_id,owner_id,generation,workspace_path,selection,?||n,?||n,?||n
      FROM seq CROSS JOIN errand_attempts WHERE errand_id=?`,
    ).run(
      completed,
      completed,
      selected,
      selected,
      selected,
      selected,
      selected,
      selected,
      selected,
    );
    db.prepare(
      `
      INSERT INTO task_session_messages
        (id,task_session_id,task_id,turn_id,author_type,content,type,created_at,updated_at)
      SELECT id,session_id,task_id,origin_turn_id,'agent','Completed worker','errand_ref',created_at,created_at
      FROM errands WHERE id LIKE ? AND id<>?`,
    ).run(selected + "%", selected);
    const frame = JSON.stringify({ type: "tool_update", tool_title: rowText });
    db.prepare(
      `DELETE FROM errand_events WHERE attempt_id=(SELECT id FROM errand_attempts WHERE errand_id=?)`,
    ).run(selected);
    db.prepare(
      `${range}
      INSERT INTO errand_events (attempt_id,stream_id,sequence,frame)
      SELECT id,stream_id,n,? FROM seq CROSS JOIN errand_attempts WHERE errand_id=?`,
    ).run(400, 400, frame, selected);
    const display = Buffer.from(rowText);
    db.prepare(
      `INSERT INTO errand_display_chunks (attempt_id,stream_id,sequence,byte_offset,kind,total_bytes,data)
      SELECT attempt_id,stream_id,sequence,0,'tool_update',?,? FROM errand_events
      WHERE attempt_id=(SELECT id FROM errand_attempts WHERE errand_id=?)`,
    ).run(display.length, display, selected);
    db.prepare(
      `UPDATE tasks SET errand_count=errand_count+? WHERE id=(SELECT task_id FROM errands WHERE id=?)`,
    ).run(completed, selected);
    db.exec("COMMIT");
  } finally {
    db.close();
  }
}

function removeHistory(backend: BackendContext, task: string, selected: string, completed: number) {
  const db = new DatabaseSync(join(backend.tmpDir, "kandev.db"));
  try {
    db.exec("PRAGMA busy_timeout=5000; PRAGMA foreign_keys=ON; BEGIN IMMEDIATE");
    const prefix = selected + "%";
    db.prepare("DELETE FROM task_session_messages WHERE id LIKE ? AND id<>?").run(prefix, selected);
    db.prepare("DELETE FROM errands WHERE id LIKE ? AND id<>?").run(prefix, selected);
    db.prepare("UPDATE tasks SET errand_count=errand_count-? WHERE id=?").run(completed, task);
    db.exec("COMMIT");
  } finally {
    db.close();
  }
}

async function observeOutput(page: Page, task: string, errand: string, limit: number) {
  const path = `/api/v1/tasks/${task}/errands/${errand}/output`;
  // The shipped UI requests 20 rows. Keep its rendering path and ask the same
  // backend for the larger page sizes used by the acceptance fixture.
  await page.route(`**${path}?*`, (route) => {
    const url = new URL(route.request().url());
    url.searchParams.set("limit", String(limit));
    return route.continue({ url: url.toString() });
  });
  await page.evaluate(
    ({ limit, outputSelector, rendered }) => {
      const observer = new MutationObserver(() => {
        if (document.querySelectorAll(outputSelector).length < limit) return;
        performance.mark(rendered);
        observer.disconnect();
      });
      observer.observe(document.body, { childList: true, subtree: true });
    },
    { limit, outputSelector, rendered },
  );
  const response = page.waitForResponse((response) => new URL(response.url()).pathname === path);
  await page
    .getByTestId("errand-entry")
    .filter({ hasText: "Trace the retry failure" })
    .getByRole("button", { name: "Inspect" })
    .click();
  const output = await response;
  const bytes = (await output.body()).length;
  const rows = page.locator(outputSelector);
  await expect(rows).toHaveCount(limit);
  const texts = await rows.allTextContents();
  expect(texts.every((text) => text === rowText)).toBe(true);
  expect(bytes).toBeLessThanOrEqual(64 * 1024);
  const hydrationMs = await page.evaluate(
    ({ path, rendered }) => {
      const ready = performance.getEntriesByName(rendered).at(-1);
      const request = performance
        .getEntriesByType("resource")
        .findLast((entry) => new URL(entry.name).pathname === path);
      if (!ready || !(request instanceof PerformanceResourceTiming)) return -1;
      return ready.startTime - request.responseEnd;
    },
    { path, rendered },
  );
  expect(hydrationMs).toBeGreaterThanOrEqual(0);
  return {
    bytes,
    hydratedRows: texts.length,
    hydratedTextBytes: Buffer.byteLength(texts.join("")),
    hydrationMs,
  };
}

async function observeParentSummary(page: Page, task: string, errand: string) {
  const response = page.waitForResponse((response) => {
    const url = new URL(response.url());
    return (
      url.pathname === `/api/v1/tasks/${task}/errands` &&
      url.searchParams.getAll("id").includes(errand) &&
      response.ok()
    );
  });
  await page.goto(`/t/${task}`);
  const body = await (await response).body();
  const summaries = JSON.parse(body.toString("utf8")) as unknown[];
  await expect(
    page.getByTestId("errand-entry").filter({ hasText: "Trace the retry failure" }),
  ).toContainText("fixture-model");
  expect(summaries.length).toBeGreaterThan(0);
  expect(summaries.length).toBeLessThanOrEqual(20);
  expect(body.length).toBeLessThanOrEqual(64 * 1024);
  return { parentSummaryBytes: body.length, parentSummaryRows: summaries.length };
}

// @covers AC-TASKS-ERRANDS-007.2
for (const completed of [0, 1000, 10000]) {
  for (const limit of [50, 200]) {
    test(`hydrate ${limit} output rows with ${completed} completed errands`, async ({
      apiClient,
      seedData,
      backend,
      testPage,
    }, testInfo) => {
      const fixture = await makeErrandTask(apiClient, seedData, backend);
      populateHistory(backend, fixture.id, completed);
      try {
        const summary = await observeParentSummary(testPage, fixture.task.id, fixture.id);
        const metrics = await observeOutput(testPage, fixture.task.id, fixture.id, limit);
        const note = JSON.stringify({ completed, limit, ...summary, ...metrics });
        console.log(note);
        await testInfo.attach("errand-history", { body: note, contentType: "application/json" });
      } finally {
        removeHistory(backend, fixture.task.id, fixture.id, completed);
        fixture.cleanup();
      }
    });
  }
}
