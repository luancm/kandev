"use client";

import { useLayoutEffect, useRef, useState, type ReactNode, type RefObject } from "react";
import { useTranslation } from "react-i18next";
import { IconArrowLeft, IconX } from "@tabler/icons-react";
import { Button } from "@kandev/ui/button";
import { Dialog, DialogContent, DialogTitle } from "@kandev/ui/dialog";
import { Skeleton } from "@kandev/ui/skeleton";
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
  "h-7 min-h-7 [@media(max-width:767px)]:h-12 [@media(max-width:767px)]:min-w-11 [@media(pointer:coarse)]:h-12 [@media(pointer:coarse)]:min-w-11";

const detailScrollClass =
  "min-h-0 flex-1 space-y-4 overflow-y-auto overscroll-contain px-3 py-3 text-sm [overflow-wrap:anywhere]";
const detailSafeArea = "pb-[max(0.75rem,env(safe-area-inset-bottom))]";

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
    accepted: () => t("task:errandReturn_accepted"),
    uncertain: () => t("task:errandReturn_uncertain"),
  };
  const delivery = entry.wake_state ?? entry.return_state ?? "pending";
  return (
    <div className="flex flex-wrap gap-x-3 gap-y-1 break-words text-xs text-muted-foreground [overflow-wrap:anywhere]">
      {profile && profile !== entry.model && <span>{profile}</span>}
      {entry.model && <span>{entry.model}</span>}
      <span>{states[entry.state]()}</span>
      <span>{returns[delivery]()}</span>
    </div>
  );
}

export function ErrandCancelButton({
  taskId,
  id,
  refresh,
  retryStop = false,
}: {
  taskId: string;
  id: string;
  refresh: () => void;
  retryStop?: boolean;
}) {
  const { t } = useTranslation();
  const { cancel, state } = useCancelErrand(taskId, id, refresh);
  const label = retryStop ? t("task:errandRetryStop") : t("task:errandCancel");
  return (
    <div className="flex flex-wrap items-center gap-2">
      {state === "error" && (
        <span role="alert" className="text-xs text-destructive">
          {retryStop ? t("task:errandRetryStopFailed") : t("task:errandCancelFailed")}
        </span>
      )}
      <Button
        className={errandButtonSize}
        variant="outline"
        disabled={state === "pending"}
        onClick={() => void cancel()}
        data-testid="errand-cancel"
      >
        {state === "pending" ? t("task:errandCancelling") : label}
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
      {report.decision_needed && (
        <div>
          <h4 className="font-medium">{t("task:errandDecisionNeeded")}</h4>
          <p>{report.decision_needed}</p>
        </div>
      )}
      {(report.outcome === "failed" || report.outcome === "blocked") && (
        <p className="text-muted-foreground">{t("task:errandPartialEdits")}</p>
      )}
    </div>
  );
}

function ErrandOutput({
  output,
  scrollRef,
}: {
  output: ReturnType<typeof useErrandOutput>;
  scrollRef: RefObject<HTMLDivElement | null>;
}) {
  const { t } = useTranslation();
  const { page, after, error, failedCursor, loading, load } = output;
  const section = useRef<HTMLElement>(null);
  const displayedCursor = useRef<string>(undefined);
  useLayoutEffect(() => {
    if (page && after !== displayedCursor.current) {
      displayedCursor.current = after;
      const scroll = scrollRef.current;
      if (scroll && section.current) {
        scroll.scrollTop +=
          section.current.getBoundingClientRect().top - scroll.getBoundingClientRect().top;
      }
    }
  }, [page, after, scrollRef]);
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

function ErrandRecoveryReason({ reason }: { reason?: string }) {
  const { t } = useTranslation();
  const reasons = {
    writer_unavailable: () => t("task:errandWriterUnavailable"),
    writer_identity_unverified: () => t("task:errandWriterIdentityUnverified"),
    writer_journal_unverified: () => t("task:errandWriterJournalUnverified"),
  } as const;
  const message =
    reason && Object.hasOwn(reasons, reason)
      ? reasons[reason as keyof typeof reasons]()
      : t("task:errandWriterStopUnverified");
  return <p role="status">{message}</p>;
}

function ErrandReturnReason({ detail }: { detail: ErrandData }) {
  const { t } = useTranslation();
  if (detail.wake_state === "uncertain") {
    return <p>{t("task:errandReturnUncertainDetail")}</p>;
  }
  if (detail.return_state !== "unavailable") return null;
  return (
    <p>
      {detail.wake_reason === "user_removed"
        ? t("task:errandReturnRemoved")
        : t("task:errandReturnOriginUnavailable")}
    </p>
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
  const scrollRef = useRef<HTMLDivElement>(null);
  const retryStop = detail.state === "stop_unconfirmed";
  const canStop = retryStop || isCancellableErrand(detail.state);
  const showFooter = canStop || detail.state === "stopping";
  return (
    <>
      <div
        ref={scrollRef}
        className={cn(detailScrollClass, !showFooter && detailSafeArea)}
        data-testid="errand-detail-scroll"
      >
        <div className="space-y-2">
          <p className="whitespace-pre-wrap">{detail.brief.prompt}</p>
          <ErrandTextList
            label={t("task:errandAssignedPaths")}
            lines={detail.brief.assigned_paths}
          />
        </div>
        <ErrandReturnReason detail={detail} />
        {detail.report && <ErrandReportContent report={detail.report} />}
        <ErrandOutput output={output} scrollRef={scrollRef} />
      </div>
      {showFooter && (
        <footer className="flex shrink-0 flex-wrap items-center justify-between gap-2 border-t px-3 pt-2 pb-[max(0.5rem,env(safe-area-inset-bottom))]">
          <div className="min-w-0 flex-1 space-y-1 text-xs text-muted-foreground [overflow-wrap:anywhere]">
            {retryStop && <ErrandRecoveryReason reason={detail.recovery_reason} />}
            <p>{t("task:errandPartialEdits")}</p>
          </div>
          {canStop && (
            <ErrandCancelButton
              taskId={taskId}
              id={detail.errand_id}
              refresh={refresh}
              retryStop={retryStop}
            />
          )}
        </footer>
      )}
    </>
  );
}

function ErrandDetailMessage({
  kind,
  retry,
}: {
  kind: ReturnType<typeof useErrandDetail>["kind"];
  retry: () => void;
}) {
  const { t } = useTranslation();
  if (kind === "loading") {
    return (
      <div className={cn(detailScrollClass, detailSafeArea)} data-testid="errand-detail-scroll">
        <p role="status" className="sr-only">
          {t("task:loading")}
        </p>
        <div aria-hidden="true" className="space-y-4">
          <div className="space-y-2">
            <Skeleton className="h-5 w-3/4 motion-reduce:animate-none" />
            <Skeleton className="h-5 w-1/3 motion-reduce:animate-none" />
          </div>
          <div className="space-y-2">
            <Skeleton className="h-5 w-1/4 motion-reduce:animate-none" />
            <Skeleton className="h-16 w-full motion-reduce:animate-none" />
          </div>
        </div>
      </div>
    );
  }
  if (kind === "error") {
    return (
      <div className="space-y-2 p-3 text-sm">
        <p role="alert">{t("task:errandDetailFailed")}</p>
        <Button className={errandButtonSize} variant="outline" onClick={retry}>
          {t("task:retry")}
        </Button>
      </div>
    );
  }
  return (
    <p role="status" className="p-3 text-sm">
      {kind === "reconnecting" && t("chat:continuationPhase_reconnecting")}
      {kind === "unavailable" && t("task:errandUnavailable")}
    </p>
  );
}

function ErrandPhoneDetail({
  heading,
  body,
  close,
}: {
  heading: ReactNode;
  body: ReactNode;
  close: () => void;
}) {
  const { t } = useTranslation();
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
        onCloseAutoFocus={(event) => event.preventDefault()}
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

export function ErrandDetailSurface({
  taskId,
  id,
  summaryDenied,
  close,
  refresh,
  invalidateSummaries,
}: {
  taskId: string;
  id: string;
  summaryDenied: boolean;
  close: () => void;
  refresh: () => void;
  invalidateSummaries: () => void;
}) {
  const { isMobile } = useResponsiveBreakpoint();
  const [revision, setRevision] = useState(0);
  const connected = useAppStore((state) => state.connection.status === "connected");
  const state = useErrandDetail(taskId, id, revision, connected && !summaryDenied);
  const output = useErrandOutput(
    taskId,
    id,
    state.kind === "ready",
    summaryDenied || state.kind === "unavailable",
  );
  const readDenied = state.kind === "unavailable" || output.error === "unavailable";
  const denied = summaryDenied || readDenied;
  useLayoutEffect(() => {
    if (readDenied) invalidateSummaries();
  }, [readDenied, invalidateSummaries]);
  const detail = state.kind === "ready" && !denied ? state.detail : undefined;
  const body = detail ? (
    <ErrandDetailBody
      detail={detail}
      output={output}
      taskId={taskId}
      refresh={() => {
        refresh();
        setRevision((value) => value + 1);
      }}
    />
  ) : (
    <ErrandDetailMessage
      kind={denied ? "unavailable" : state.kind}
      retry={() => setRevision((value) => value + 1)}
    />
  );
  const heading = (detail || (!denied && state.kind === "loading")) && (
    <div className="min-h-17 space-y-1 px-3 pb-2 [overflow-wrap:anywhere]">
      {detail ? (
        <>
          <h3 className="line-clamp-2 text-sm font-semibold">{detail.brief.name}</h3>
          <ErrandStatus entry={detail} />
        </>
      ) : (
        <div aria-hidden="true" className="space-y-1">
          <Skeleton className="h-5 w-2/3 motion-reduce:animate-none" />
          <Skeleton className="h-4 w-1/2 motion-reduce:animate-none" />
          <Skeleton className="h-4 w-1/3 motion-reduce:animate-none" />
        </div>
      )}
    </div>
  );
  if (isMobile) return <ErrandPhoneDetail heading={heading} body={body} close={close} />;
  return <ErrandDesktopDetail heading={heading} body={body} close={close} />;
}

function ErrandDesktopDetail({
  heading,
  body,
  close,
}: {
  heading: ReactNode;
  body: ReactNode;
  close: () => void;
}) {
  const { t } = useTranslation();
  const closeButton = useRef<HTMLButtonElement>(null);
  const focusedControl = useRef<HTMLElement>(null);
  useLayoutEffect(() => {
    closeButton.current?.focus({ preventScroll: true });
  }, []);
  useLayoutEffect(() => {
    const previous = focusedControl.current;
    if (previous && !previous.isConnected && document.activeElement === document.body) {
      closeButton.current?.focus({ preventScroll: true });
    }
  });
  return (
    <aside
      aria-label={t("task:errandDetail")}
      onFocusCapture={(event) => {
        focusedControl.current = event.target as HTMLElement;
      }}
      onBlurCapture={(event) => {
        if (event.relatedTarget && !event.currentTarget.contains(event.relatedTarget)) {
          focusedControl.current = null;
        }
      }}
      onKeyDown={(event) => {
        if (event.key !== "Escape" || event.defaultPrevented) return;
        event.preventDefault();
        event.stopPropagation();
        close();
      }}
      data-testid="errand-desktop-detail"
      className="flex min-h-0 w-[min(42%,24rem)] min-w-0 shrink-0 flex-col border-s bg-background"
    >
      <header className="shrink-0 border-b">
        <div className="flex items-center justify-between gap-2 px-3 py-1">
          <h2 className="text-sm font-semibold">{t("task:errandDetail")}</h2>
          <Button
            ref={closeButton}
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
