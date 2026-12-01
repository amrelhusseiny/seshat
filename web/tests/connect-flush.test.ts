import { afterEach, describe, expect, it, vi } from "vitest";
import { setAccessToken } from "@/auth-state";
import { flushMemoContent } from "@/connect";

const requestOnce = async () => {
  const calls: { url: string; init: RequestInit }[] = [];
  const fetchMock = vi.fn(async (input: unknown, init?: RequestInit) => {
    calls.push({ url: String(input), init: init ?? {} });
    // The transport decodes a reply; the request is what this test is about.
    throw new Error("offline");
  });
  vi.stubGlobal("fetch", fetchMock);
  await flushMemoContent("memos/one", "text").catch(() => undefined);
  return calls[0];
};

describe("flushing a memo's text as the page goes away", () => {
  afterEach(() => {
    vi.unstubAllGlobals();
    setAccessToken(null);
  });

  it("sends the update as a request the browser finishes on its own", async () => {
    setAccessToken("token", new Date(Date.now() + 60 * 60_000));

    const call = await requestOnce();

    expect(call.url).toContain("/memos.api.MemoService/UpdateMemo");
    expect(call.init.keepalive).toBe(true);
    expect(new Headers(call.init.headers).get("authorization")).toBe("Bearer token");
    expect(call.init.body).toBeTruthy();
  });

  it("sends it without a token rather than not at all", async () => {
    const call = await requestOnce();

    expect(call.init.keepalive).toBe(true);
    expect(new Headers(call.init.headers).get("authorization")).toBeNull();
  });
});
