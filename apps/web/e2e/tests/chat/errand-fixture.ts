import { createHash, randomUUID } from "node:crypto";
import { join } from "node:path";
import type { Locator, Page } from "@playwright/test";
import type { BackendContext } from "../../fixtures/backend";
import { expect, type SeedData } from "../../fixtures/test-base";
import { waitForFiniteAnimations } from "../../helpers/animations";
import type { ApiClient } from "../../helpers/api-client";
import { DatabaseSync } from "../../helpers/node-sqlite";
import { waitForAgentMessage } from "../../helpers/session";

export const briefName = "Trace the retry failure";
export const outputMarker = "First error: retry budget exhausted";

export async function holdInitialErrandDetail(page: Page, taskId: string, errandId: string) {
  const requested = Promise.withResolvers<void>();
  const hold = Promise.withResolvers<void>();
  await page.route(
    `**/api/v1/tasks/${taskId}/errands/${errandId}`,
    async (route) => {
      requested.resolve();
      await hold.promise;
      await route.continue();
    },
    { times: 1 },
  );
  return {
    release: hold.resolve,
    async captureLoading(detail: Locator, label: string, screenshotPath: string) {
      await requested.promise;
      await expect(detail.getByRole("status")).toHaveText(label);
      const scroll = detail.getByTestId("errand-detail-scroll");
      const skeletons = scroll.locator('[data-slot="skeleton"]');
      await expect(skeletons.first()).toBeInViewport();
      await waitForFiniteAnimations(detail);
      await page.screenshot({ path: screenshotPath, animations: "disabled" });
      const loadingTop = await scroll.evaluate((element) => element.getBoundingClientRect().top);
      hold.resolve();
      return async () => {
        await expect(skeletons).toHaveCount(0);
        const readyTop = await scroll.evaluate((element) => element.getBoundingClientRect().top);
        expect(readyTop).toBeCloseTo(loadingTop, 0);
      };
    },
  };
}

export function errandReadingPosition(entry: Locator) {
  return entry.evaluate((element) => {
    const transcript = element.closest(".chat-message-list");
    if (!transcript) throw new Error("Missing parent transcript");
    return {
      offset: element.getBoundingClientRect().top - transcript.getBoundingClientRect().top,
      scrollTop: transcript.scrollTop,
      remaining: transcript.scrollHeight - transcript.clientHeight - transcript.scrollTop,
    };
  });
}

export async function makeErrandTask(
  api: ApiClient,
  seed: SeedData,
  backend: BackendContext,
  withHistory = false,
) {
  const task = await api.createTaskWithAgent(
    seed.workspaceId,
    "Errand parent",
    seed.agentProfileId,
    {
      workflow_id: seed.workflowId,
      workflow_step_id: seed.startStepId,
      repository_ids: [seed.repositoryId],
      description: 'e2e:message("Parent kept reviewing the handler.")',
    },
  );
  if (!task.session_id) throw new Error("Missing errand parent session");
  await waitForAgentMessage(api, task.session_id, "Parent kept reviewing the handler.");
  if (withHistory) await api.seedAgentMessages(task.session_id, 16, "Earlier parent note");
  const fixture = seedErrand(backend, task.id, task.session_id);
  if (withHistory) await api.seedAgentMessages(task.session_id, 16, "Later parent note");
  return { task, sessionId: task.session_id, ...fixture };
}

export function seedErrand(backend: BackendContext, task: string, session: string) {
  const id = randomUUID();
  const attempt = randomUUID();
  const stream = randomUUID();
  const now = new Date().toISOString();
  const db = new DatabaseSync(join(backend.tmpDir, "kandev.db"));
  db.exec("PRAGMA busy_timeout=5000");
  try {
    db.exec("BEGIN IMMEDIATE");
    const result = db
      .prepare(
        `INSERT INTO errands
      (id,workspace_id,task_id,session_id,incarnation_id,origin_turn_id,request_id,fingerprint,brief,profile_id,model,state,created_at)
      SELECT ?,t.workspace_id,t.id,s.id,s.queue_incarnation_id,turn.id,?,?,?,'codex-acp','fixture-model','running',?
      FROM tasks t JOIN task_sessions s ON s.task_id=t.id
      JOIN task_session_turns turn ON turn.task_session_id=s.id AND turn.task_id=t.id
      WHERE t.id=? AND s.id=? ORDER BY turn.started_at DESC LIMIT 1`,
      )
      .run(
        id,
        id,
        id,
        JSON.stringify({
          name: briefName,
          prompt: "Read retry.log.",
          assigned_paths: ["retry.log"],
        }),
        now,
        task,
        session,
      );
    if (result.changes !== 1) throw new Error("Missing origination turn for errand fixture");
    // Reserve an in-flight allocation without an attached writer. The real
    // cancel endpoint must persist intent and wait for confirmation.
    db.prepare(
      `INSERT INTO errand_attempts
      (id,errand_id,token,phase,environment_id,owner_id,generation,workspace_path,selection,execution_id,submission_id,stream_id)
      VALUES (?,?,?,'allocating','fixture',?,1,'','[]',?,?,?)`,
    ).run(attempt, id, id, task, id, id, stream);
    db.prepare(
      `INSERT INTO task_session_messages
      (id,task_session_id,task_id,turn_id,author_type,content,type,created_at,updated_at)
      SELECT id,session_id,task_id,origin_turn_id,'agent',?,'errand_ref',created_at,created_at FROM errands WHERE id=?`,
    ).run(briefName, id);
    const insertFrame = db.prepare(
      "INSERT INTO errand_events (attempt_id,stream_id,sequence,frame) VALUES (?,?,?,?)",
    );
    const insertDisplay = db.prepare(
      `INSERT INTO errand_display_chunks (attempt_id,stream_id,sequence,byte_offset,kind,total_bytes,data)
      VALUES (?,?,?,0,?,?,?)`,
    );
    const earlyChunks = ["Worker", " observation 1\n"];
    for (let sequence = 1; sequence <= 40; sequence++) {
      const text = earlyChunks[sequence - 1] ?? `Worker observation ${sequence}\n`.repeat(4);
      const frame = JSON.stringify(
        sequence === 21
          ? { type: "tool_update", tool_title: outputMarker }
          : { type: "message_chunk", text },
      );
      const kind = sequence === 21 ? "tool_update" : "message_chunk";
      const display = Buffer.from(sequence === 21 ? outputMarker : text);
      insertFrame.run(attempt, stream, sequence, frame);
      insertDisplay.run(attempt, stream, sequence, kind, display.length, display);
    }
    db.prepare("UPDATE tasks SET errand_count=errand_count+1 WHERE id=?").run(task);
    db.exec("COMMIT");
  } finally {
    db.close();
  }
  return {
    id,
    cleanup: () => {
      const db = new DatabaseSync(join(backend.tmpDir, "kandev.db"));
      db.exec("PRAGMA busy_timeout=5000; PRAGMA foreign_keys=ON");
      try {
        db.prepare("DELETE FROM task_session_messages WHERE id=?").run(id);
        db.prepare("DELETE FROM errands WHERE id=?").run(id);
        db.prepare("UPDATE tasks SET errand_count=errand_count-1 WHERE id=?").run(task);
      } finally {
        db.close();
      }
    },
  };
}

export const blockedReport = {
  outcome: "blocked",
  summary: "The retry trace needs a source selection.",
  evidence: ["retry.log:21 recorded HTTP 503."],
  touched_paths: ["notes/retry-findings.md"],
  decision_needed: "Choose the caller or server trace.",
};

export function retainBlockedReport(backend: BackendContext, id: string) {
  const db = new DatabaseSync(join(backend.tmpDir, "kandev.db"));
  const payload = JSON.stringify(blockedReport);
  try {
    db.exec("PRAGMA busy_timeout=5000; BEGIN IMMEDIATE");
    // Simulate a settled report from a replaced origin. The production return worker
    // must retire the pending outbox entry and leave the report available for inspection.
    db.prepare(
      "UPDATE errands SET state='blocked',intent='blocked',incarnation_id=?,report=? WHERE id=?",
    ).run(randomUUID(), payload, id);
    db.prepare("UPDATE errand_attempts SET phase='released',stop_receipt=? WHERE errand_id=?").run(
      JSON.stringify({ Class: "linux_cgroup_v2", Empty: true }),
      id,
    );
    db.prepare(
      "INSERT INTO errand_returns (errand_id,input_id,message_id,occurrence_key,payload,digest) VALUES (?,?,?,?,?,?)",
    ).run(
      id,
      randomUUID(),
      randomUUID(),
      `errand:${id}:result:v1`,
      payload,
      createHash("sha256").update(payload).digest("hex"),
    );
    db.exec("COMMIT");
  } finally {
    db.close();
  }
}

export function revokeErrandScope(backend: BackendContext, id: string) {
  const db = new DatabaseSync(join(backend.tmpDir, "kandev.db"));
  try {
    db.exec("PRAGMA busy_timeout=5000");
    db.prepare("UPDATE errands SET workspace_id=? WHERE id=?").run(randomUUID(), id);
  } finally {
    db.close();
  }
}
