import { act, renderHook, waitFor } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { ApiError } from "@/lib/api/client";
import { readErrandOutput } from "@/lib/api/domains/errands-api";
import { groupErrandOutput, useErrandOutput } from "./use-errands";

vi.mock("@/lib/api/domains/errands-api", () => ({
  readErrandOutput: vi.fn(),
}));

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
