import { describe, expect, it } from "vitest";
import { emojiName, findEmoji, loadEmojiOptions } from "@/lib/emoji";
import { FULLY_QUALIFIED_EMOJI } from "@/utils/tag-unicode-data";

describe("reaction emoji catalog", () => {
  it("includes the complete Unicode emoji set with names", async () => {
    const options = await loadEmojiOptions();
    expect(options.map(({ emoji }) => emoji)).toEqual(FULLY_QUALIFIED_EMOJI);
    expect(options.every(({ name }) => name.length > 0)).toBe(true);
  });
  it("finds names, aliases, skin tones, flags and pasted sequences", async () => {
    const options = await loadEmojiOptions();
    expect(findEmoji(options, ":thumbsup:").some(({ emoji }) => emoji === "👍")).toBe(true);
    expect(findEmoji(options, "tada").some(({ emoji }) => emoji === "🎉")).toBe(true);
    expect(findEmoji(options, "medium skin tone thumbs up").some(({ emoji }) => emoji === "👍🏽")).toBe(true);
    expect(findEmoji(options, "singapore").map(({ emoji }) => emoji)).toContain("🇸🇬");
    expect(findEmoji(options, "👩‍💻").map(({ emoji }) => emoji)).toEqual(["👩‍💻"]);
    expect(findEmoji(options, "no-such-emoji")).toEqual([]);
  });
  it("names common reactions without the catalog and the rest once it is loaded", async () => {
    expect(emojiName("👀")).toBe("eyes");
    expect(emojiName("not-an-emoji")).toBe("not-an-emoji");
    await loadEmojiOptions();
    expect(emojiName("🦊")).toBe("fox");
  });
});
