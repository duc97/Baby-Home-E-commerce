/** Bounds the gateway and catalog enforce too (characters, after trimming). */
export const SEARCH_MIN = 2;
export const SEARCH_MAX = 100;

/** The trimmed query when it is searchable, else null: missing, repeated (`?q=a&q=b`), has control characters, too short or too long. */
export function searchQuery(raw: string | string[] | undefined): string | null {
  if (typeof raw !== "string") return null;
  const q = raw.trim();
  if (/\p{Cc}/u.test(q)) return null; // control characters (NUL included) are never a search
  const length = [...q].length; // code points, like the backend
  return length >= SEARCH_MIN && length <= SEARCH_MAX ? q : null;
}
