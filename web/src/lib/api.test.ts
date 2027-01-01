import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { ApiError, http } from "@/lib/api";

type Tracked<T> = {
  settled: boolean;
  ok?: boolean;
  value?: T;
  reason?: unknown;
};

function track<T>(promise: Promise<T>): { state: Tracked<T>; done: Promise<void> } {
  const state: Tracked<T> = { settled: false };
  const done = promise.then(
    (value) => {
      state.settled = true;
      state.ok = true;
      state.value = value;
    },
    (reason: unknown) => {
      state.settled = true;
      state.ok = false;
      state.reason = reason;
    },
  );
  return { state, done };
}

function stallingFetch() {
  return vi.fn(
    (_input: RequestInfo | URL, init?: RequestInit) =>
      new Promise<Response>((_resolve, reject) => {
        const signal = init?.signal;
        if (signal?.aborted) {
          reject(signal.reason);
          return;
        }
        signal?.addEventListener("abort", () => reject(signal.reason), { once: true });
      }),
  );
}

describe("Maixu http deadline", () => {
  beforeEach(() => {
    localStorage.clear();
    vi.useFakeTimers();
  });

  afterEach(() => {
    vi.useRealTimers();
    vi.unstubAllGlobals();
    vi.restoreAllMocks();
  });

  it("rejects a never-resolving fetch only after the default 15s deadline with ApiError status 0", async () => {
    const fetchMock = stallingFetch();
    vi.stubGlobal("fetch", fetchMock);

    const { state, done } = track(http("/slow"));
    await vi.advanceTimersByTimeAsync(14_999);

    expect(fetchMock).toHaveBeenCalledTimes(1);
    expect(state.settled).toBe(false);
    const requestSignal = fetchMock.mock.calls[0]?.[1]?.signal;

    await vi.advanceTimersByTimeAsync(1);
    expect(state.settled).toBe(true);
    await done;

    expect(state.ok).toBe(false);
    expect(state.reason).toBeInstanceOf(ApiError);
    expect((state.reason as ApiError).name).toBe("ApiError");
    expect((state.reason as ApiError).status).toBe(0);
    expect((state.reason as ApiError).message).toContain("请求超时");
    expect(requestSignal).toBeInstanceOf(AbortSignal);
    expect(requestSignal?.aborted).toBe(true);
    expect(vi.getTimerCount()).toBe(0);
  });

  it("honors an internal timeoutMs option without leaking it into fetch init", async () => {
    const fetchMock = stallingFetch();
    vi.stubGlobal("fetch", fetchMock);

    const { state, done } = track(http("/slow", { timeoutMs: 50 }));
    await vi.advanceTimersByTimeAsync(49);
    expect(state.settled).toBe(false);

    await vi.advanceTimersByTimeAsync(1);
    expect(state.settled).toBe(true);
    await done;

    expect(state.reason).toBeInstanceOf(ApiError);
    expect((state.reason as ApiError).status).toBe(0);
    expect((state.reason as ApiError).message).toContain("请求超时");
    expect(fetchMock.mock.calls[0]?.[1]).not.toHaveProperty("timeoutMs");
    expect(vi.getTimerCount()).toBe(0);
  });

  it("preserves the caller AbortSignal reason when the caller cancels first", async () => {
    const fetchMock = stallingFetch();
    vi.stubGlobal("fetch", fetchMock);
    const caller = new AbortController();
    const reason = new Error("caller cancelled");

    const { state, done } = track(http("/slow", { signal: caller.signal }));
    const requestSignal = fetchMock.mock.calls[0]?.[1]?.signal;
    caller.abort(reason);
    await vi.advanceTimersByTimeAsync(15_000);
    await done;

    expect(state.settled).toBe(true);
    expect(state.ok).toBe(false);
    expect(state.reason).toBe(reason);
    expect(state.reason).not.toBeInstanceOf(ApiError);
    expect(requestSignal?.aborted).toBe(true);
    expect(vi.getTimerCount()).toBe(0);
  });

  it("honors a caller signal that was already aborted before the request", async () => {
    const fetchMock = stallingFetch();
    vi.stubGlobal("fetch", fetchMock);
    const caller = new AbortController();
    const reason = new Error("already aborted");
    caller.abort(reason);

    const { state, done } = track(http("/slow", { signal: caller.signal }));
    await done;

    expect(state.settled).toBe(true);
    expect(state.reason).toBe(reason);
    expect(fetchMock.mock.calls[0]?.[1]?.signal?.aborted).toBe(true);
    expect(vi.getTimerCount()).toBe(0);
  });

  it("throws ApiError with the HTTP status for an ordinary 500 response", async () => {
    const json = vi.fn(async () => ({ error: "backend exploded" }));
    vi.stubGlobal("fetch", vi.fn(async () => ({ ok: false, status: 500, json }) as unknown as Response));

    await expect(http("/boom")).rejects.toMatchObject({
      name: "ApiError",
      status: 500,
      message: "backend exploded",
    });
    expect(vi.getTimerCount()).toBe(0);
  });

  it("returns parsed JSON for a successful response and clears the deadline timer", async () => {
    const json = vi.fn(async () => ({ ok: true }));
    vi.stubGlobal("fetch", vi.fn(async () => ({ ok: true, status: 200, json }) as unknown as Response));

    await expect(http<{ ok: boolean }>("/health")).resolves.toEqual({ ok: true });
    expect(json).toHaveBeenCalledTimes(1);
    expect(vi.getTimerCount()).toBe(0);
  });

  it("returns undefined for 204 responses without parsing JSON", async () => {
    const json = vi.fn(async () => {
      throw new Error("204 must not parse JSON");
    });
    vi.stubGlobal("fetch", vi.fn(async () => ({ ok: true, status: 204, json }) as unknown as Response));

    await expect(http("/no-content")).resolves.toBeUndefined();
    expect(json).not.toHaveBeenCalled();
    expect(vi.getTimerCount()).toBe(0);
  });

  it("clears the deadline timer when fetch rejects with a network error", async () => {
    const failure = new TypeError("network down");
    vi.stubGlobal(
      "fetch",
      vi.fn(async () => {
        throw failure;
      }),
    );

    await expect(http("/down")).rejects.toBe(failure);
    expect(vi.getTimerCount()).toBe(0);
  });
});