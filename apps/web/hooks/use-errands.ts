import { useCallback, useEffect, useRef, useState } from "react";
import { ApiError } from "@/lib/api/client";
import {
  cancelErrand,
  readErrand,
  readErrandOutput,
  readErrandSummaries,
  type ErrandDetail,
  type ErrandOutputPage,
  type ErrandOutputItem,
  type ErrandState,
  type ErrandSummary,
} from "@/lib/api/domains/errands-api";

const pollInterval = 2_000;
const maxVisibleEntries = 20;

export function isCancellableErrand(state?: ErrandState) {
  return state === "starting" || state === "running";
}

function shouldRefresh(entry: ErrandSummary) {
  return (
    isCancellableErrand(entry.state) ||
    entry.state === "stopping" ||
    entry.state === "stop_unconfirmed" ||
    !entry.return_state ||
    entry.return_state === "pending"
  );
}

function unavailable(error: unknown) {
  return error instanceof ApiError && [401, 403, 404].includes(error.status);
}

export function useErrandSummaries(taskId: string | null) {
  const [visible, setVisible] = useState<string[]>([]);
  const [snapshot, setSnapshot] = useState<Record<string, ErrandSummary | null>>({});
  const [revision, setRevision] = useState(0);
  const markVisible = useCallback((id: string, value: boolean) => {
    setVisible((current) => {
      if (current.includes(id) === value) return current;
      return value ? [...current, id] : current.filter((entry) => entry !== id);
    });
  }, []);
  const refresh = useCallback(() => setRevision((value) => value + 1), []);

  useEffect(() => {
    if (!taskId || visible.length === 0) return;
    const ids = visible.slice(0, maxVisibleEntries);
    const controller = new AbortController();
    const { signal } = controller;
    let timer: ReturnType<typeof setTimeout>;
    async function read() {
      if (!taskId) return;
      try {
        const entries = await readErrandSummaries(taskId, ids, signal);
        if (signal.aborted) return;
        const byId = new Map(entries.map((entry) => [entry.errand_id, entry]));
        setSnapshot(Object.fromEntries(ids.map((id) => [id, byId.get(id) ?? null])));
        if (entries.some(shouldRefresh)) timer = setTimeout(read, pollInterval);
      } catch (error) {
        if (signal.aborted) return;
        setSnapshot({});
        if (!unavailable(error)) timer = setTimeout(read, pollInterval);
      }
    }
    void read();
    return () => {
      controller.abort();
      clearTimeout(timer);
    };
  }, [taskId, visible, revision]);

  return { snapshot: visible.length ? snapshot : {}, markVisible, refresh };
}

type DetailState =
  | { kind: "loading" | "unavailable" | "error" }
  | { kind: "ready"; detail: ErrandDetail };

export function useErrandDetail(taskId: string, id: string, revision: number) {
  const [state, setState] = useState<DetailState>({ kind: "loading" });
  useEffect(() => {
    const controller = new AbortController();
    const { signal } = controller;
    let timer: ReturnType<typeof setTimeout>;
    async function read() {
      try {
        const detail = await readErrand(taskId, id, signal);
        if (signal.aborted) return;
        setState({ kind: "ready", detail });
        if (shouldRefresh(detail)) timer = setTimeout(read, pollInterval);
      } catch (error) {
        if (signal.aborted) return;
        setState({ kind: unavailable(error) ? "unavailable" : "error" });
        if (!unavailable(error)) timer = setTimeout(read, pollInterval);
      }
    }
    void read();
    return () => {
      controller.abort();
      clearTimeout(timer);
    };
  }, [taskId, id, revision]);
  return state;
}

export function useCancelErrand(taskId: string, id: string, refresh: () => void) {
  const request = useRef<AbortController | null>(null);
  const [state, setState] = useState<"idle" | "pending" | "error">("idle");
  useEffect(() => () => request.current?.abort(), []);
  const cancel = async () => {
    if (request.current) return;
    const controller = new AbortController();
    request.current = controller;
    setState("pending");
    try {
      await cancelErrand(taskId, id, controller.signal);
      if (controller.signal.aborted) return;
      refresh();
      setState("idle");
    } catch {
      if (controller.signal.aborted) return;
      refresh();
      setState("error");
    } finally {
      request.current = null;
    }
  };
  return { cancel, state };
}

type OutputState = { page?: ErrandOutputPage; after?: string; error?: "unavailable" | "failed" };

export function useErrandOutput(taskId: string, id: string) {
  const [state, setState] = useState<OutputState>({});
  const [loading, setLoading] = useState(false);
  const active = useRef<AbortController | null>(null);
  const load = useCallback(
    async (after?: string) => {
      if (active.current) return;
      const request = new AbortController();
      active.current = request;
      setLoading(true);
      try {
        const page = await readErrandOutput(taskId, id, request.signal, after);
        if (!request.signal.aborted) setState({ page, after });
      } catch (error) {
        if (!request.signal.aborted) {
          setState({ after, error: unavailable(error) ? "unavailable" : "failed" });
        }
      } finally {
        if (active.current === request) active.current = null;
        if (!request.signal.aborted) setLoading(false);
      }
    },
    [taskId, id],
  );
  useEffect(() => {
    void load();
    return () => {
      active.current?.abort();
      active.current = null;
    };
  }, [load]);
  return { ...state, loading, load };
}

export function groupErrandOutput(items: ErrandOutputItem[]): ErrandOutputItem[] {
  const groups: ErrandOutputItem[] = [];
  for (const item of items) {
    const previous = groups.at(-1);
    if (previous?.kind === "message_chunk" && item.kind === previous.kind) {
      previous.text += item.text;
    } else {
      groups.push({ ...item });
    }
  }
  return groups;
}
