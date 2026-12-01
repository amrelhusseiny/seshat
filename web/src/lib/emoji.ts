import { loadWithReload } from "@/utils/lazy";

const COMMON_EMOJI = ["👍", "❤️", "🎉", "😄", "👀", "🚀", "🙏", "🔥"];
const aliases: Record<string, string> = {
  "👍": "thumbsup thumbs up +1 like yes approve",
  "👎": "thumbsdown thumbs down -1 dislike no",
  "❤️": "love heart",
  "🎉": "tada party celebration",
  "😄": "smile happy laugh",
  "🙏": "thanks thank you please pray",
  "💯": "100 hundred",
};

/**
 * Names for the emoji people actually react with, so a reaction pill reads as
 * "thumbs up" instead of a bare glyph. Anything else falls back to the glyph,
 * which screen readers announce from their own Unicode tables.
 */
const REACTION_NAMES: Record<string, string> = {
  "👍": "thumbs up",
  "👎": "thumbs down",
  "❤️": "red heart",
  "💚": "green heart",
  "💙": "blue heart",
  "💜": "purple heart",
  "🧡": "orange heart",
  "💛": "yellow heart",
  "🤍": "white heart",
  "🖤": "black heart",
  "💔": "broken heart",
  "🎉": "party popper",
  "🎊": "confetti ball",
  "🚀": "rocket",
  "🔥": "fire",
  "👀": "eyes",
  "🙏": "folded hands",
  "💯": "hundred points",
  "✅": "check mark button",
  "❌": "cross mark",
  "⭐": "star",
  "🌟": "glowing star",
  "💩": "pile of poo",
  "🎂": "birthday cake",
  "🍺": "beer mug",
  "🍻": "clinking beer mugs",
  "☕": "hot beverage",
  "🍕": "pizza",
  "💪": "flexed biceps",
  "👏": "clapping hands",
  "🤝": "handshake",
  "🙌": "raising hands",
  "👌": "OK hand",
  "✌️": "victory hand",
  "🤞": "crossed fingers",
  "👋": "waving hand",
  "🤗": "smiling face with open hands",
  "💡": "light bulb",
  "⚡": "high voltage",
  "✨": "sparkles",
  "🎯": "bullseye",
  "😀": "grinning face",
  "😄": "grinning face with smiling eyes",
  "😁": "beaming face with smiling eyes",
  "😂": "face with tears of joy",
  "🤣": "rolling on the floor laughing",
  "😊": "smiling face with smiling eyes",
  "😍": "smiling face with heart-eyes",
  "🥰": "smiling face with hearts",
  "😘": "face blowing a kiss",
  "😎": "smiling face with sunglasses",
  "🤔": "thinking face",
  "😮": "face with open mouth",
  "😢": "crying face",
  "😭": "loudly crying face",
  "😡": "enraged face",
  "😅": "grinning face with sweat",
  "🥳": "partying face",
  "🤯": "exploding head",
  "🫡": "saluting face",
  "🤩": "star-struck",
  "😱": "face screaming in fear",
  "😴": "sleeping face",
  "🙈": "see-no-evil monkey",
};

export interface EmojiOption {
  emoji: string;
  name: string;
  search: string;
}

const buildOptions = (emoji: readonly (readonly [string, string])[]): EmojiOption[] =>
  emoji.map(([glyph, name]) => ({ emoji: glyph, name, search: `${name} ${aliases[glyph] ?? ""}`.toLowerCase() }));

let optionsPromise: Promise<EmojiOption[]> | undefined;
let optionsByGlyph: Map<string, EmojiOption> | undefined;

/**
 * The full Unicode catalog is several thousand names, which is more than a page
 * of memos needs: it is 165 KB of the initial JavaScript because every card
 * mounts a reaction picker. Load it the first time one actually opens.
 */
export const loadEmojiOptions = () =>
  (optionsPromise ??= loadWithReload(async () => {
    const { EMOJI } = await import("./emoji-data");
    const options = buildOptions(EMOJI);
    optionsByGlyph = new Map(options.map((option) => [option.emoji, option]));
    return options;
  }));

export function findEmoji(options: EmojiOption[], query: string) {
  const terms = query.trim().toLowerCase().replaceAll(":", "").replaceAll("_", " ").split(/\s+/).filter(Boolean);
  if (!terms.length) {
    // The most-used reactions first, then everything else in Unicode order.
    const common = COMMON_EMOJI.flatMap((glyph) => options.find((option) => option.emoji === glyph) ?? []);
    return [...common, ...options.filter((option) => !COMMON_EMOJI.includes(option.emoji))];
  }
  const glyph = query.trim();
  return options.filter((option) => option.emoji === glyph || terms.every((term) => option.search.includes(term)));
}

/** Names one glyph: curated for reactions, the catalog once it is loaded, else the glyph. */
export const emojiName = (emoji: string) => REACTION_NAMES[emoji] ?? optionsByGlyph?.get(emoji)?.name ?? emoji;
