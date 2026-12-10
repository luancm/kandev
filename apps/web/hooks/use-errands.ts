import { useCallback, useEffect, useMemo, useRef, useState } from "react";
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
    entry.return_state === "pending" ||
    (entry.return_state === "queued" && entry.wake_state !== "accepted")
  );
}

function unavailable(error: unknown) {
  return error instanceof ApiError && [401, 403, 404].includes(error.status);
}

type SummarySnapshot = Record<string, ErrandSummary | null>;

export function useErrandSummaries(
  taskId: string | null,
  connected: boolean,
  incarnation?: string,
) {
  const scope = useMemo(
    () => ({ taskId, connected, incarnation }),
    [taskId, connected, incarnation],
  );
  const [visible, setVisible] = useState<string[]>([]);
  const [snapshot, setSnapshot] = useState<{ scope: typeof scope; entries: SummarySnapshot }>();
  const [revision, setRevision] = useState(0);
  const activeRead = useRef<AbortController>(null);
  const markVisible = useCallback((id: string, value: boolean) => {
    setVisible((current) => {
      if (current.includes(id) === value) return current;
      return value ? [...current, id] : current.filter((entry) => entry !== id);
    });
  }, []);
  const refresh = useCallback(() => setRevision((value) => value + 1), []);
  const invalidate = useCallback(() => {
    activeRead.current?.abort();
    setSnapshot(undefined);
    refresh();
  }, [refresh]);

  useEffect(() => {
    if (!connected || !taskId || visible.length === 0) {
      setSnapshot(undefined);
      return;
    }
    const ids = visible.slice(0, maxVisibleEntries);
    const controller = new AbortController();
    activeRead.current = controller;
    const { signal } = controller;
    let timer: ReturnType<typeof setTimeout>;
    async function read() {
      if (!taskId || signal.aborted) return;
      try {
        const entries = await readErrandSummaries(taskId, ids, signal);
        if (signal.aborted) return;
        const byId = new Map(entries.map((entry) => [entry.errand_id, entry]));
        setSnapshot({
          scope,
          entries: Object.fromEntries(ids.map((id) => [id, byId.get(id) ?? null])),
        });
        if (entries.some(shouldRefresh)) timer = setTimeout(read, pollInterval);
      } catch (error) {
        if (signal.aborted) return;
        if (unavailable(error)) {
          setSnapshot({ scope, entries: Object.fromEntries(ids.map((id) => [id, null])) });
        } else {
          setSnapshot(undefined);
          timer = setTimeout(read, pollInterval);
        }
      }
    }
    void read();
    return () => {
      controller.abort();
      activeRead.current = null;
      clearTimeout(timer);
    };
  }, [taskId, visible, revision, connected, scope]);

  return {
    snapshot: visible.length && snapshot?.scope === scope ? snapshot.entries : {},
    markVisible,
    refresh,
    invalidate,
  };
}

type DetailState =
  | { kind: "loading" | "reconnecting" | "unavailable" | "error" }
  | { kind: "ready"; detail: ErrandDetail };

export function useErrandDetail(taskId: string, id: string, revision: number, connected: boolean) {
  const scope = useMemo(() => ({ taskId, id, connected }), [taskId, id, connected]);
  const [result, setResult] = useState<{ scope: typeof scope; state: DetailState }>();
  useEffect(() => {
    if (!connected) {
      setResult(undefined);
      return;
    }
    const controller = new AbortController();
    const { signal } = controller;
    let timer: ReturnType<typeof setTimeout>;
    async function read() {
      try {
        const detail = await readErrand(taskId, id, signal);
        if (signal.aborted) return;
        setResult({ scope, state: { kind: "ready", detail } });
        if (shouldRefresh(detail)) timer = setTimeout(read, pollInterval);
      } catch (error) {
        if (signal.aborted) return;
        setResult({ scope, state: { kind: unavailable(error) ? "unavailable" : "error" } });
        if (!unavailable(error)) timer = setTimeout(read, pollInterval);
      }
    }
    void read();
    return () => {
      controller.abort();
      clearTimeout(timer);
    };
  }, [taskId, id, revision, connected, scope]);
  if (!connected) return { kind: "reconnecting" } as const;
  return result?.scope === scope ? result.state : ({ kind: "loading" } as const);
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

type OutputState = {
  page?: ErrandOutputPage;
  after?: string;
  failedCursor?: string;
  error?: "unavailable" | "failed";
};

export function useErrandOutput(taskId: string, id: string, authorized = true, denied = false) {
  const identity = useMemo(() => ({ taskId, id }), [taskId, id]);
  const scope = useMemo(() => ({ identity, authorized }), [identity, authorized]);
  const [result, setResult] = useState<{ scope: typeof scope; state: OutputState }>();
  const [loading, setLoading] = useState(false);
  const committed = useRef<{ identity: typeof identity; after?: string }>(null);
  const active = useRef<AbortController | null>(null);
  const load = useCallback(
    async (after?: string) => {
      if (!authorized || active.current) return;
      const request = new AbortController();
      active.current = request;
      setLoading(true);
      try {
        const page = await readErrandOutput(taskId, id, request.signal, after);
        if (request.signal.aborted) return;
        committed.current = { identity, after };
        setResult({ scope, state: { page, after } });
      } catch (error) {
        if (request.signal.aborted) return;
        if (unavailable(error)) {
          committed.current = null;
          setResult({ scope, state: { error: "unavailable" } });
        } else {
          setResult((previous) => ({
            scope,
            state: {
              ...(previous?.scope === scope ? previous.state : {}),
              error: "failed",
              failedCursor: after,
            },
          }));
        }
      } finally {
        if (active.current === request) {
          active.current = null;
          setLoading(false);
        }
      }
    },
    [taskId, id, identity, scope, authorized],
  );
  useEffect(() => {
    if (!authorized) {
      setResult(undefined);
      if (denied) committed.current = null;
      return;
    }
    void load(committed.current?.identity === identity ? committed.current.after : undefined);
    return () => {
      active.current?.abort();
      active.current = null;
    };
  }, [authorized, denied, identity, load]);

  return { ...(result?.scope === scope ? result.state : {}), loading, load };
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
