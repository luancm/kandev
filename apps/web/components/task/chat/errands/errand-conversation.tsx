"use client";

import {
  createContext,
  useCallback,
  useContext,
  useEffect,
  useMemo,
  useRef,
  useState,
  type ReactNode,
} from "react";
import { Button } from "@kandev/ui/button";
import { useAppStore } from "@/components/state-provider";
import { useTranslation } from "react-i18next";
import { isCancellableErrand, useErrandSummaries } from "@/hooks/use-errands";
import type { ErrandReport, ErrandSummary } from "@/lib/api/domains/errands-api";
import type { Message } from "@/lib/types/http";
import {
  ErrandCancelButton,
  ErrandDetailSurface,
  ErrandReportContent,
  ErrandStatus,
  errandButtonSize,
} from "./errand-detail";

type ErrandConversation = {
  taskId: string;
  snapshot: Record<string, ErrandSummary | null>;
  markVisible: (id: string, value: boolean) => void;
  inspect: (id: string, trigger: HTMLButtonElement) => void;
  refresh: () => void;
};
const ErrandContext = createContext<ErrandConversation | null>(null);

export function ErrandConversationScope({
  taskId,
  sessionId,
  children,
}: {
  taskId: string | null;
  sessionId: string | null | undefined;
  children: ReactNode;
}) {
  const incarnation = useAppStore((state) =>
    sessionId ? state.taskSessions.items[sessionId]?.queue_incarnation_id : undefined,
  );
  const [active, setActive] = useState<{ id: string; incarnation?: string }>();
  const trigger = useRef<HTMLButtonElement>(null);
  const connected = useAppStore((state) => state.connection.status === "connected");
  const { snapshot, markVisible, refresh, invalidate } = useErrandSummaries(
    taskId,
    connected,
    incarnation,
  );
  const inspect = useCallback(
    (id: string, button: HTMLButtonElement) => {
      trigger.current = button;
      setActive({ id, incarnation });
    },
    [incarnation],
  );
  const close = useCallback(() => {
    const entry = trigger.current;
    setActive(undefined);
    requestAnimationFrame(() => entry?.focus({ preventScroll: true }));
  }, []);
  const scope = useMemo(
    () => (taskId ? { taskId, snapshot, markVisible, inspect, refresh } : null),
    [taskId, snapshot, markVisible, inspect, refresh],
  );
  return (
    <ErrandContext.Provider value={scope}>
      <div className="flex h-full min-h-0 min-w-0">
        <div className="min-w-0 flex-1">{children}</div>
        {taskId && active && active.incarnation === incarnation && (
          <ErrandDetailSurface
            key={active.id}
            taskId={taskId}
            id={active.id}
            summaryDenied={snapshot[active.id] === null}
            close={close}
            refresh={refresh}
            invalidateSummaries={invalidate}
          />
        )}
      </div>
    </ErrandContext.Provider>
  );
}

function useObservedEntry(id: string, markVisible?: ErrandConversation["markVisible"]) {
  const entryRef = useRef<HTMLDivElement>(null);
  useEffect(() => {
    const node = entryRef.current;
    if (!node || !markVisible) return;
    if (typeof IntersectionObserver === "undefined") {
      markVisible(id, true);
      return () => markVisible(id, false);
    }
    const observer = new IntersectionObserver(([entry]) => markVisible(id, entry.isIntersecting));
    observer.observe(node);
    return () => {
      observer.disconnect();
      markVisible(id, false);
    };
  }, [id, markVisible]);
  return entryRef;
}

export function ErrandEntry({ message }: { message: Message }) {
  const { t } = useTranslation();
  const scope = useContext(ErrandContext);
  const entryRef = useObservedEntry(message.id, scope?.markVisible);
  const summary = scope?.snapshot[message.id];
  if (!scope) return null;
  return (
    <div
      ref={entryRef}
      className="space-y-1.5 rounded-md border px-3 py-2 [overflow-wrap:anywhere]"
      data-testid="errand-entry"
    >
      <div className="font-medium">{message.content}</div>
      {summary && <ErrandStatus entry={summary} />}
      {summary === null && <p className="text-xs">{t("task:errandUnavailable")}</p>}
      {summary?.report_summary && (
        <p className="line-clamp-2 text-sm text-muted-foreground">
          {summary.state === "cancelled" ? t("task:errandPartialEdits") : summary.report_summary}
        </p>
      )}
      <div className="flex flex-wrap gap-1">
        <Button
          className={errandButtonSize}
          variant="secondary"
          onClick={(event) => scope.inspect(message.id, event.currentTarget)}
        >
          {t("task:errandInspect")}
        </Button>
        {summary && isCancellableErrand(summary.state) && (
          <ErrandCancelButton taskId={scope.taskId} id={message.id} refresh={scope.refresh} />
        )}
      </div>
    </div>
  );
}

export function ErrandReturn({ message }: { message: Message }) {
  const { t } = useTranslation();
  let report: ErrandReport | undefined;
  try {
    report = JSON.parse(message.content) as ErrandReport;
  } catch {
    // Older reports may contain plain text.
  }
  return (
    <div className="space-y-1.5 rounded-md border px-3 py-2 text-sm">
      <div className="text-xs text-muted-foreground">{t("task:errandReturnedReport")}</div>
      {report && typeof report.summary === "string" ? (
        <ErrandReportContent report={report} />
      ) : (
        <p>{message.content}</p>
      )}
    </div>
  );
}
