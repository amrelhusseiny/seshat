import { describe, expect, it } from "vitest";
import { memoExportUrl } from "@/lib/memo-export";

describe("memoExportUrl", () => {
  it("exports the whole account with no options", () => {
    expect(memoExportUrl("steven")).toBe("/file/users/steven/export");
  });

  it("encodes a username", () => {
    expect(memoExportUrl("first last")).toBe("/file/users/first%20last/export");
  });

  it("builds a selection and omits empty values", () => {
    const url = new URL(
      memoExportUrl("steven", { ids: [" one ", "", "two"], filter: '  "work" in tags  ', attachments: false, vectors: true }),
      "http://localhost",
    );
    expect(url.pathname).toBe("/file/users/steven/export");
    expect(url.searchParams.get("ids")).toBe("one,two");
    expect(url.searchParams.get("filter")).toBe('"work" in tags');
    expect(url.searchParams.get("attachments")).toBe("0");
    expect(url.searchParams.get("vectors")).toBe("1");
  });

  it("keeps attachments unless they are explicitly excluded", () => {
    const url = new URL(memoExportUrl("steven", { attachments: true }), "http://localhost");
    expect(url.search).toBe("");
  });
});
