import { Visibility } from "@/types/proto/api/memo_service_pb";

/** Proto enum names, as stored in user settings and sent in filter expressions. */
const VISIBILITY_NAMES: Record<Visibility, string> = {
  [Visibility.VISIBILITY_UNSPECIFIED]: "VISIBILITY_UNSPECIFIED",
  [Visibility.PRIVATE]: "PRIVATE",
  [Visibility.SPACE]: "SPACE",
  [Visibility.PROTECTED]: "PROTECTED",
  [Visibility.PUBLIC]: "PUBLIC",
};

/** Unknown or empty names fall back to PRIVATE so a bad value never widens a memo's audience. */
export const convertVisibilityFromString = (visibility: string): Visibility => {
  const match = Object.keys(VISIBILITY_NAMES).find((key) => VISIBILITY_NAMES[Number(key) as Visibility] === visibility);
  return match ? (Number(match) as Visibility) : Visibility.PRIVATE;
};

export const convertVisibilityToString = (visibility: Visibility) => VISIBILITY_NAMES[visibility] ?? "PRIVATE";
