import { act, renderHook, waitFor } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { ApiError } from "@/lib/api/client";
import { readErrand, readErrandOutput, readErrandSummaries } from "@/lib/api/domains/errands-api";
import {
  groupErrandOutput,
  useErrandDetail,
  useErrandOutput,
  useErrandSummaries,
} from "./use-errands";

vi.mock("@/lib/api/domains/errands-api", () => ({
  readErrand: vi.fn(),
  readErrandOutput: vi.fn(),
  readErrandSummaries: vi.fn(),
}));

beforeEach(() => vi.resetAllMocks());

describe("errand output", () => {
  // @covers AC-TASKS-ERRANDS-006.1, AC-TASKS-ERRANDS-007.1
  it("requests only the selected page and discards output after access is denied", async () => {
    const read = vi.mocked(readErrandOutput);
    read.mockResolvedValueOnce({
      items: [{ sequence: 1, offset: 0, kind: "message_chunk", text: "first" }],
      next_cursor: "page-two",
    });
    read.mockResolvedValueOnce({
      items: [{ sequence: 2, offset: 0, kind: "message_chunk", text: "second" }],
    });
    read.mockRejectedValueOnce(new ApiError("unavailable", 404, null));
    const { result } = renderHook(() => useErrandOutput("parent", "errand"));
    await waitFor(() => expect(result.current.page?.items[0].text).toBe("first"));
    expect(read).toHaveBeenCalledTimes(1);

    await act(() => result.current.load(result.current.page?.next_cursor));
    expect(read).toHaveBeenLastCalledWith("parent", "errand", expect.any(AbortSignal), "page-two");
    expect(result.current.page?.items[0].text).toBe("second");

    await act(() => result.current.load());
    expect(result.current.error).toBe("unavailable");
    expect(result.current.page).toBeUndefined();
  });
});

// @covers AC-TASKS-ERRANDS-006.1
it("keeps adjacent provider text readable and leaves tool output in sequence", () => {
  const item = (sequence: number, kind: string, text: string) => ({
    sequence,
    offset: 0,
    kind,
    text,
  });
  const result = groupErrandOutput([
    item(1, "message_chunk", "I"),
    item(2, "message_chunk", "’ll run the trace."),
    item(3, "tool_call", "sh trace.sh"),
    item(4, "message_chunk", "Found the first failure."),
  ]);
  expect(result).toEqual([
    item(1, "message_chunk", "I’ll run the trace."),
    item(3, "tool_call", "sh trace.sh"),
    item(4, "message_chunk", "Found the first failure."),
  ]);
});

const detail = {
  errand_id: "errand",
  profile_id: "profile",
  model: "model",
  state: "blocked",
  return_state: "unavailable",
  brief: { name: "Retry trace", prompt: "Read the trace" },
} as const;

// @covers AC-TASKS-ERRANDS-006.2, AC-TASKS-ERRANDS-007.1
it("reauthorizes settled detail when reconnecting and discards the previous scope", async () => {
  const read = vi.mocked(readErrand);
  read.mockResolvedValueOnce(detail);
  const { result, rerender } = renderHook(
    ({ task, connected }) => useErrandDetail(task, "errand", 0, connected),
    { initialProps: { task: "parent", connected: true } },
  );
  await waitFor(() => expect(result.current).toEqual({ kind: "ready", detail }));
  rerender({ task: "parent", connected: false });
  expect(result.current.kind).toBe("reconnecting");

  let completeOldRead!: (value: typeof detail) => void;
  read.mockImplementationOnce(() => new Promise((resolve) => (completeOldRead = resolve)));
  rerender({ task: "parent", connected: true });
  expect(result.current.kind).toBe("loading");

  read.mockRejectedValueOnce(new ApiError("unavailable", 404, null));
  rerender({ task: "foreign", connected: true });
  await waitFor(() => expect(result.current.kind).toBe("unavailable"));
  await act(() => completeOldRead(detail));
  expect(result.current).toEqual({ kind: "unavailable" });
});

it("reauthorizes visible summaries after reconnect even when a return is settled", async () => {
  const read = vi.mocked(readErrandSummaries);
  read
    .mockResolvedValueOnce([detail])
    .mockRejectedValueOnce(new ApiError("unavailable", 404, null));
  const { result, rerender } = renderHook(
    ({ connected }) => useErrandSummaries("parent", connected),
    { initialProps: { connected: true } },
  );
  act(() => result.current.markVisible("errand", true));
  await waitFor(() => expect(result.current.snapshot.errand).toEqual(detail));
  rerender({ connected: false });
  expect(result.current.snapshot).toEqual({});
  rerender({ connected: true });
  await waitFor(() => expect(result.current.snapshot.errand).toBeNull());
});

// @covers AC-TASKS-ERRANDS-007.1
it("clears cached summaries on denial and fences an outstanding batch", async () => {
  const read = vi.mocked(readErrandSummaries);
  const stale = Promise.withResolvers<(typeof detail)[]>();
  const fresh = Promise.withResolvers<(typeof detail)[]>();
  read
    .mockResolvedValueOnce([detail])
    .mockReturnValueOnce(stale.promise)
    .mockReturnValueOnce(fresh.promise);
  const { result } = renderHook(() => useErrandSummaries("parent", true));
  act(() => result.current.markVisible("errand", true));
  await waitFor(() => expect(result.current.snapshot.errand).toEqual(detail));

  act(() => result.current.refresh());
  expect(read).toHaveBeenCalledTimes(2);
  act(() => result.current.invalidate());
  expect(result.current.snapshot).toEqual({});
  expect(read).toHaveBeenCalledTimes(3);

  await act(() => stale.resolve([detail]));
  expect(result.current.snapshot).toEqual({});
  await act(() => fresh.resolve([]));
  expect(result.current.snapshot.errand).toBeNull();
});

const firstPage = {
  items: [{ sequence: 1, offset: 0, kind: "message_chunk", text: "partial output" }],
  next_cursor: "page-two",
};
const secondPage = { items: [{ sequence: 2, offset: 0, kind: "message_chunk", text: "page two" }] };

// @covers AC-TASKS-ERRANDS-006.2
it("keeps the last good page when a later page fails and retries the failed cursor", async () => {
  const read = vi.mocked(readErrandOutput);
  read.mockResolvedValueOnce(firstPage).mockRejectedValueOnce(new Error("network"));
  read.mockResolvedValueOnce(secondPage);
  const { result } = renderHook(() => useErrandOutput("parent", "errand"));
  await waitFor(() => expect(result.current.page).toEqual(firstPage));
  await act(() => result.current.load("page-two"));
  expect(result.current.page).toEqual(firstPage);
  expect(result.current.error).toBe("failed");
  await act(() => result.current.load(result.current.failedCursor));
  expect(result.current.page).toEqual(secondPage);
  expect(result.current.after).toBe("page-two");
});

// @covers AC-TASKS-ERRANDS-007.1
it("resumes the committed cursor only after reauthorization and clears it on denial", async () => {
  const read = vi.mocked(readErrandOutput);
  read.mockResolvedValueOnce(firstPage).mockResolvedValueOnce(secondPage);
  const { result, rerender } = renderHook(
    ({ authorized }) => useErrandOutput("parent", "errand", authorized),
    { initialProps: { authorized: true } },
  );
  await waitFor(() => expect(result.current.page).toEqual(firstPage));
  await act(() => result.current.load("page-two"));
  rerender({ authorized: false });
  expect(result.current.page).toBeUndefined();
  read.mockRejectedValueOnce(new ApiError("unavailable", 404, null));
  rerender({ authorized: true });
  await waitFor(() => expect(result.current.error).toBe("unavailable"));
  expect(read).toHaveBeenLastCalledWith("parent", "errand", expect.any(AbortSignal), "page-two");
  expect(result.current.page).toBeUndefined();
  rerender({ authorized: false });
  read.mockResolvedValueOnce(firstPage);
  rerender({ authorized: true });
  await waitFor(() => expect(result.current.page).toEqual(firstPage));
  expect(read).toHaveBeenLastCalledWith("parent", "errand", expect.any(AbortSignal), undefined);
});
