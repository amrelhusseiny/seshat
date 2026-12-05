import { describe, expect, it } from "vitest";
import { Visibility } from "@/types/proto/api/memo_service_pb";
import { convertVisibilityFromString, convertVisibilityToString } from "@/utils/memo";

describe("visibility names", () => {
  it.each([Visibility.PRIVATE, Visibility.SPACE, Visibility.PROTECTED, Visibility.PUBLIC])("round-trips %s", (value) => {
    expect(convertVisibilityFromString(convertVisibilityToString(value))).toBe(value);
  });

  it("falls back to PRIVATE for an unknown or empty name", () => {
    expect(convertVisibilityFromString("")).toBe(Visibility.PRIVATE);
    expect(convertVisibilityFromString("UNKNOWN")).toBe(Visibility.PRIVATE);
  });
});
