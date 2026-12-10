import { fetchJson } from "../client";

export type ErrandState =
  | "starting"
  | "running"
  | "stopping"
  | "stop_unconfirmed"
  | "succeeded"
  | "failed"
  | "blocked"
  | "cancelled";

export type ErrandSummary = {
  errand_id: string;
  profile_id: string;
  model: string;
  state: ErrandState;
  return_state?: "pending" | "queued" | "unavailable";
  wake_state?: "queued" | "accepted" | "unavailable" | "uncertain";
  wake_reason?: string;
  recovery_reason?: string;
  report_summary?: string;
};

export type ErrandReport = {
  outcome: ErrandState;
  summary: string;
  evidence?: string[];
  touched_paths?: string[];
  decision_needed?: string;
};

export type ErrandDetail = ErrandSummary & {
  brief: { name: string; prompt: string; assigned_paths?: string[] };
  report?: ErrandReport;
};

export type ErrandOutputItem = {
  sequence: number;
  offset: number;
  kind: string;
  text: string;
};
export type ErrandOutputPage = { items: ErrandOutputItem[]; next_cursor?: string };

function route(taskId: string, errandId?: string) {
  const base = `/api/v1/tasks/${encodeURIComponent(taskId)}/errands`;
  return errandId ? `${base}/${encodeURIComponent(errandId)}` : base;
}

export function readErrandSummaries(taskId: string, ids: string[], signal: AbortSignal) {
  const query = new URLSearchParams();
  for (const id of ids) query.append("id", id);
  return fetchJson<ErrandSummary[]>(`${route(taskId)}?${query}`, { init: { signal } });
}

export function readErrand(taskId: string, id: string, signal: AbortSignal) {
  return fetchJson<ErrandDetail>(route(taskId, id), { init: { signal } });
}

export function readErrandOutput(taskId: string, id: string, signal: AbortSignal, after?: string) {
  const query = new URLSearchParams({ limit: "20" });
  if (after) query.set("after", after);
  return fetchJson<ErrandOutputPage>(`${route(taskId, id)}/output?${query}`, { init: { signal } });
}

export function cancelErrand(taskId: string, id: string, signal: AbortSignal) {
  return fetchJson<ErrandDetail>(`${route(taskId, id)}/cancel`, {
    init: { method: "POST", signal },
  });
}
