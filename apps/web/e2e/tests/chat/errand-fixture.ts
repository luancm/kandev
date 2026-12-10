import { randomUUID } from "node:crypto";
import { join } from "node:path";
import type { BackendContext } from "../../fixtures/backend";
import type { SeedData } from "../../fixtures/test-base";
import type { ApiClient } from "../../helpers/api-client";
import { DatabaseSync } from "../../helpers/node-sqlite";
import { waitForAgentMessage } from "../../helpers/session";

export const briefName = "Trace the retry failure";
export const outputMarker = "First error: retry budget exhausted";

export async function makeErrandTask(api: ApiClient, seed: SeedData, backend: BackendContext) {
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
  const fixture = seedErrand(backend, task.id, task.session_id);
  return { task, ...fixture };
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
    const earlyChunks = ["Worker", " observation 1\n"];
    for (let sequence = 1; sequence <= 40; sequence++) {
      const text = earlyChunks[sequence - 1] ?? `Worker observation ${sequence}\n`.repeat(4);
      const frame = JSON.stringify(
        sequence === 21
          ? { type: "tool_update", tool_title: outputMarker }
          : { type: "message_chunk", text },
      );
      insertFrame.run(attempt, stream, sequence, frame);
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
