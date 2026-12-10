"use client";

import { useEffect, useLayoutEffect, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { IconArrowLeft, IconX } from "@tabler/icons-react";
import { Button } from "@kandev/ui/button";
import { Dialog, DialogContent, DialogTitle } from "@kandev/ui/dialog";
import { useAppStore } from "@/components/state-provider";
import { cn } from "@/lib/utils";
import { useResponsiveBreakpoint } from "@/hooks/use-responsive-breakpoint";
import {
  groupErrandOutput,
  isCancellableErrand,
  useCancelErrand,
  useErrandDetail,
  useErrandOutput,
} from "@/hooks/use-errands";
import type {
  ErrandDetail as ErrandData,
  ErrandReport,
  ErrandSummary,
} from "@/lib/api/domains/errands-api";

export const errandButtonSize =
  "h-7 min-h-7 [@media(max-width:767px)]:h-12 [@media(pointer:coarse)]:h-12";

export function ErrandStatus({ entry }: { entry: ErrandSummary }) {
  const { t } = useTranslation();
  const profile = useAppStore(
    (state) =>
      state.agentProfiles.items.find((item) => item.id === entry.profile_id)?.label ||
      entry.profile_id,
  );
  const states = {
    starting: () => t("task:errandState_starting"),
    running: () => t("task:errandState_running"),
    stopping: () => t("task:errandState_stopping"),
    stop_unconfirmed: () => t("task:errandState_stop_unconfirmed"),
    succeeded: () => t("task:errandState_succeeded"),
    failed: () => t("task:errandState_failed"),
    blocked: () => t("task:errandState_blocked"),
    cancelled: () => t("task:errandState_cancelled"),
  };
  const returns = {
    pending: () => t("task:errandReturn_pending"),
    queued: () => t("task:errandReturn_queued"),
    unavailable: () => t("task:errandReturn_unavailable"),
  };
  return (
    <div className="flex flex-wrap gap-x-3 gap-y-1 break-words text-xs text-muted-foreground [overflow-wrap:anywhere]">
      {profile && profile !== entry.model && <span>{profile}</span>}
      {entry.model && <span>{entry.model}</span>}
      <span>{states[entry.state]()}</span>
      <span>{returns[entry.return_state ?? "pending"]()}</span>
    </div>
  );
}

export function ErrandCancelButton({
  taskId,
  id,
  refresh,
}: {
  taskId: string;
  id: string;
  refresh: () => void;
}) {
  const { t } = useTranslation();
  const { cancel, state } = useCancelErrand(taskId, id, refresh);
  return (
    <div className="flex flex-wrap items-center gap-2">
      {state === "error" && (
        <span role="alert" className="text-xs text-destructive">
          {t("task:errandCancelFailed")}
        </span>
      )}
      <Button
        className={errandButtonSize}
        variant="outline"
        disabled={state === "pending"}
        onClick={() => void cancel()}
        data-testid="errand-cancel"
      >
        {t(state === "pending" ? "task:errandCancelling" : "task:errandCancel")}
      </Button>
    </div>
  );
}

function ErrandTextList({ label, lines }: { label: string; lines?: string[] }) {
  if (!lines?.length) return null;
  return (
    <div className="space-y-1">
      <h4 className="font-medium">{label}</h4>
      <ul className="list-disc space-y-1 ps-4">
        {lines.map((text, index) => (
          <li key={index}>{text}</li>
        ))}
      </ul>
    </div>
  );
}

export function ErrandReportContent({ report }: { report: ErrandReport }) {
  const { t } = useTranslation();
  return (
    <div className="space-y-2 break-words [overflow-wrap:anywhere]" data-testid="errand-report">
      <p className="font-medium">
        {report.outcome === "cancelled" ? t("task:errandPartialEdits") : report.summary}
      </p>
      <ErrandTextList label={t("task:errandEvidence")} lines={report.evidence} />
      <ErrandTextList label={t("task:errandTouchedFiles")} lines={report.touched_paths} />
      {report.decision_needed && <p>{report.decision_needed}</p>}
    </div>
  );
}

function ErrandOutput({ output }: { output: ReturnType<typeof useErrandOutput> }) {
  const { t } = useTranslation();
  const { page, after, error, failedCursor, loading, load } = output;
  const section = useRef<HTMLElement>(null);
  const displayedCursor = useRef<string>(undefined);
  useLayoutEffect(() => {
    if (page && after !== displayedCursor.current) {
      displayedCursor.current = after;
      section.current?.scrollIntoView({ block: "start" });
    }
  }, [page, after]);
  if (error === "unavailable") return <p role="status">{t("task:errandUnavailable")}</p>;
  const next = page?.next_cursor;
  const resetLabel = after ? t("task:errandFirstPage") : t("task:errandRefreshOutput");
  return (
    <section ref={section} className="space-y-2">
      <h4 className="font-medium">{t("task:errandOutput")}</h4>
      {loading && !page && <p role="status">{t("task:loading")}</p>}
      {error && <p role="alert">{t("task:errandOutputFailed")}</p>}
      {page?.items.length === 0 && <p>{t("task:errandNoOutput")}</p>}
      {groupErrandOutput(page?.items ?? []).map((item) => (
        <pre
          key={`${item.sequence}:${item.offset}`}
          className="whitespace-pre-wrap break-words rounded bg-muted/50 px-2 py-1 text-xs [overflow-wrap:anywhere]"
        >
          {item.text}
        </pre>
      ))}
      <div className="flex flex-wrap gap-2">
        <Button
          className={errandButtonSize}
          variant="ghost"
          disabled={loading}
          onClick={() => void load(error ? failedCursor : undefined)}
        >
          {error ? t("task:retry") : resetLabel}
        </Button>
        {next && !error && (
          <Button
            className={errandButtonSize}
            variant="outline"
            disabled={loading}
            onClick={() => void load(next)}
          >
            {t("task:errandLoadMore")}
          </Button>
        )}
      </div>
    </section>
  );
}

function ErrandDetailBody({
  detail,
  taskId,
  refresh,
  output,
}: {
  detail: ErrandData;
  taskId: string;
  refresh: () => void;
  output: ReturnType<typeof useErrandOutput>;
}) {
  const { t } = useTranslation();
  return (
    <>
      <div
        className="min-h-0 flex-1 space-y-4 overflow-y-auto overscroll-contain px-3 py-3 text-sm [overflow-wrap:anywhere]"
        data-testid="errand-detail-scroll"
      >
        <div className="space-y-2">
          <p className="whitespace-pre-wrap">{detail.brief.prompt}</p>
          <ErrandTextList
            label={t("task:errandAssignedPaths")}
            lines={detail.brief.assigned_paths}
          />
        </div>
        {detail.report && <ErrandReportContent report={detail.report} />}
        <ErrandOutput output={output} />
      </div>
      {isCancellableErrand(detail.state) && (
        <footer className="flex shrink-0 flex-wrap items-center justify-between gap-2 border-t px-3 pt-2 pb-[max(0.5rem,env(safe-area-inset-bottom))]">
          <p className="text-xs text-muted-foreground">{t("task:errandPartialEdits")}</p>
          <ErrandCancelButton taskId={taskId} id={detail.errand_id} refresh={refresh} />
        </footer>
      )}
    </>
  );
}

export function ErrandDetailSurface({
  taskId,
  id,
  close,
  refresh,
}: {
  taskId: string;
  id: string;
  close: () => void;
  refresh: () => void;
}) {
  const { t } = useTranslation();
  const { isMobile } = useResponsiveBreakpoint();
  const [revision, setRevision] = useState(0);
  const connected = useAppStore((state) => state.connection.status === "connected");
  const state = useErrandDetail(taskId, id, revision, connected);
  const output = useErrandOutput(taskId, id, state.kind === "ready", state.kind === "unavailable");
  const denied = state.kind === "unavailable" || output.error === "unavailable";
  useEffect(() => {
    if (denied) refresh();
  }, [denied, refresh]);
  const body =
    state.kind === "ready" && !denied ? (
      <ErrandDetailBody
        detail={state.detail}
        output={output}
        taskId={taskId}
        refresh={() => {
          refresh();
          setRevision((value) => value + 1);
        }}
      />
    ) : (
      <p role="status" className="p-3 text-sm">
        {state.kind === "reconnecting" && t("chat:continuationPhase_reconnecting")}
        {state.kind === "loading" && t("task:loading")}
        {(denied || state.kind === "error") && t("task:errandUnavailable")}
      </p>
    );
  const heading = state.kind === "ready" && !denied && (
    <div className="space-y-1 px-3 pb-2 [overflow-wrap:anywhere]">
      <h3 className="line-clamp-2 text-sm font-semibold">{state.detail.brief.name}</h3>
      <ErrandStatus entry={state.detail} />
    </div>
  );
  if (isMobile) {
    return (
      <Dialog
        open
        onOpenChange={(open) => {
          if (!open) close();
        }}
      >
        <DialogContent
          data-testid="errand-phone-detail"
          showCloseButton={false}
          enterConfirms={false}
          aria-describedby={undefined}
          className="inset-0 flex h-dvh max-w-none translate-x-0 translate-y-0 flex-col gap-0 overflow-hidden rounded-none border-none p-0 sm:max-w-none"
        >
          <header className="shrink-0 border-b pt-[env(safe-area-inset-top)]">
            <div className="flex items-center gap-3 px-2">
              <Button className={errandButtonSize} variant="ghost" onClick={close}>
                <IconArrowLeft aria-hidden />
                {t("common:back")}
              </Button>
              <DialogTitle className="text-sm">{t("task:errandDetail")}</DialogTitle>
            </div>
            {heading}
          </header>
          {body}
        </DialogContent>
      </Dialog>
    );
  }
  return (
    <aside
      aria-label={t("task:errandDetail")}
      data-testid="errand-desktop-detail"
      className="flex min-h-0 w-[min(42%,24rem)] min-w-0 shrink-0 flex-col border-s bg-background"
    >
      <header className="shrink-0 border-b">
        <div className="flex items-center justify-between gap-2 px-3 py-1">
          <h2 className="text-sm font-semibold">{t("task:errandDetail")}</h2>
          <Button
            className={cn(errandButtonSize, "w-7 [@media(pointer:coarse)]:w-12")}
            variant="ghost"
            size="icon-sm"
            aria-label={t("common:close")}
            onClick={close}
          >
            <IconX aria-hidden />
          </Button>
        </div>
        {heading}
      </header>
      {body}
    </aside>
  );
}
