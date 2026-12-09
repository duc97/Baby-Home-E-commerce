import type { LocaleJson } from "./gen/content/v1/content_pb";

// Shapes of the content admin API (backend/libs/proto/content/v1/admin.proto, protojson: enums by name).
// lib/wire.ts checks these against the types generated from the proto.
export const BLOCK_TYPES = [
  "BLOCK_TYPE_HEADING",
  "BLOCK_TYPE_TEXT",
  "BLOCK_TYPE_QUOTE",
  "BLOCK_TYPE_LIST",
] as const;
export type BlockType = (typeof BLOCK_TYPES)[number];
export type Block = { type: BlockType; text: string; items: { title: string; text: string }[] };
export type Translation = { title: string; slug: string; excerpt: string; blocks: Block[] };
export type Author = { id: string; name: string; role: Record<string, string> };
export type Tag = { id: string; slug: string; names: Record<string, string> };
export type Article = {
  id: string;
  status: string;
  version: number;
  authorId: string;
  readMinutes: number;
  tagIds: string[];
  translations: Record<string, Translation>;
  oldSlugs: { locale: LocaleJson; slug: string }[];
  publishedAt: string | null;
  updatedAt: string | null;
};

/** Only the non-empty entries: the API refuses an empty name/role in a locale map. */
export const filled = (m: Record<string, string>) =>
  Object.fromEntries(
    Object.entries(m)
      .filter(([, v]) => v.trim())
      .map(([k, v]) => [k, v.trim()]),
  );
