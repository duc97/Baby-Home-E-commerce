"use client";

import { useState } from "react";
import { useTranslations } from "next-intl";
import { api } from "@/lib/api";
import {
  BLOCK_TYPES,
  type Article,
  type Author,
  type Block,
  type Tag,
  type Translation,
} from "@/lib/content";
import { Btn, Card, Field, useLoad } from "@/components/ui";

const LOCALES = ["vi", "en"] as const;
type Locale = (typeof LOCALES)[number];

const emptyTr = (): Translation => ({ title: "", slug: "", excerpt: "", blocks: [] });

// A LIST block carries only items, every other type only text.
const clean = (x: Translation): Translation => ({
  ...x,
  blocks: x.blocks.map((b) =>
    b.type === "BLOCK_TYPE_LIST"
      ? { type: b.type, text: "", items: b.items }
      : { type: b.type, text: b.text, items: [] },
  ),
});

export type ArticleBody = {
  authorId: string;
  readMinutes: number;
  tagIds: string[];
  translations: Record<string, Translation>;
};

/** Authors, read time, tags and the two translations with their blocks; vi is required, en optional. */
export function ArticleEditor({
  article,
  busy,
  onSubmit,
}: {
  article?: Article;
  busy: boolean;
  onSubmit: (b: ArticleBody) => void;
}) {
  const t = useTranslations("article");
  const authors = useLoad(() => api<{ authors: Author[] }>("GET", "content/authors"), "authors")
    .data?.authors;
  const tags = useLoad(() => api<{ tags: Tag[] }>("GET", "content/tags"), "tags").data?.tags;
  const [authorId, setAuthorId] = useState(article?.authorId ?? "");
  const [readMinutes, setReadMinutes] = useState(article?.readMinutes ?? 5);
  const [tagIds, setTagIds] = useState<string[]>(article?.tagIds ?? []);
  const [tr, setTr] = useState<Record<Locale, Translation>>({
    vi: { ...emptyTr(), ...article?.translations.vi },
    en: { ...emptyTr(), ...article?.translations.en },
  });
  const [tab, setTab] = useState<Locale>("vi");
  const cur = tr[tab];
  const setCur = (patch: Partial<Translation>) => setTr({ ...tr, [tab]: { ...cur, ...patch } });
  const setBlocks = (blocks: Block[]) => setCur({ blocks });

  return (
    <form
      className="flex flex-col gap-4"
      onSubmit={(e) => {
        e.preventDefault();
        const translations: Record<string, Translation> = { vi: clean(tr.vi) };
        if (tr.en.title.trim()) translations.en = clean(tr.en); // en only once it has a title: a translation is never deleted
        onSubmit({ authorId, readMinutes, tagIds, translations });
      }}
    >
      <Card>
        <div className="flex flex-wrap items-end gap-3">
          <Field label={t("author")}>
            <select value={authorId} onChange={(e) => setAuthorId(e.target.value)} required>
              <option value="">—</option>
              {authors?.map((a) => (
                <option key={a.id} value={a.id}>
                  {a.name}
                </option>
              ))}
            </select>
          </Field>
          <Field label={t("readMinutes")}>
            <input
              type="number"
              min={1}
              max={120}
              value={readMinutes}
              onChange={(e) => setReadMinutes(Number(e.target.value))}
              className="w-24"
            />
          </Field>
        </div>
        <div className="mt-3 flex flex-wrap gap-3 text-sm">
          <span className="font-semibold text-label">{t("tags")}:</span>
          {tags?.map((g) => (
            <label key={g.id} className="flex items-center gap-1">
              <input
                type="checkbox"
                checked={tagIds.includes(g.id)}
                onChange={(e) =>
                  setTagIds(e.target.checked ? [...tagIds, g.id] : tagIds.filter((x) => x !== g.id))
                }
              />
              {g.names.vi || g.slug}
            </label>
          ))}
        </div>
      </Card>
      <Card>
        <div className="mb-3 flex gap-2">
          {LOCALES.map((l) => (
            <Btn key={l} kind={l === tab ? "primary" : "plain"} onClick={() => setTab(l)}>
              {t(`locale_${l}`)}
            </Btn>
          ))}
        </div>
        <div className="grid gap-3 md:grid-cols-2">
          <Field label={t("titleField")}>
            <input
              value={cur.title}
              onChange={(e) => setCur({ title: e.target.value })}
              required={tab === "vi"}
              maxLength={200}
            />
          </Field>
          <Field label={t("slug")}>
            <input
              value={cur.slug}
              onChange={(e) => setCur({ slug: e.target.value })}
              required={tab === "vi" || cur.title.trim() !== ""}
              pattern="[a-z0-9]+(-[a-z0-9]+)*"
              maxLength={200}
            />
          </Field>
        </div>
        <Field label={t("excerpt")}>
          <textarea
            rows={2}
            value={cur.excerpt}
            onChange={(e) => setCur({ excerpt: e.target.value })}
            maxLength={500}
          />
        </Field>
        <h2>{t("blocks")}</h2>
        <BlockList blocks={cur.blocks} onChange={setBlocks} />
      </Card>
      <p className="text-xs text-muted">{t("viRequired")}</p>
      <div>
        <Btn kind="primary" type="submit" disabled={busy}>
          {article ? t("save") : t("create")}
        </Btn>
      </div>
    </form>
  );
}

function BlockList({ blocks, onChange }: { blocks: Block[]; onChange: (b: Block[]) => void }) {
  const t = useTranslations("article");
  const set = (i: number, patch: Partial<Block>) =>
    onChange(blocks.map((b, j) => (j === i ? { ...b, ...patch } : b)));
  const move = (i: number, d: number) => {
    const next = [...blocks];
    [next[i], next[i + d]] = [next[i + d], next[i]];
    onChange(next);
  };
  return (
    <div className="flex flex-col gap-3">
      {blocks.map((b, i) => (
        <div key={i} className="rounded-sm border border-border-2 p-3">
          <div className="mb-2 flex flex-wrap items-center gap-2">
            <select
              value={b.type}
              onChange={(e) => set(i, { type: e.target.value as Block["type"] })}
            >
              {BLOCK_TYPES.map((bt) => (
                <option key={bt} value={bt}>
                  {t(bt)}
                </option>
              ))}
            </select>
            <Btn disabled={i === 0} onClick={() => move(i, -1)} aria-label={t("up")}>
              ↑
            </Btn>
            <Btn
              disabled={i === blocks.length - 1}
              onClick={() => move(i, 1)}
              aria-label={t("down")}
            >
              ↓
            </Btn>
            <Btn kind="danger" onClick={() => onChange(blocks.filter((_, j) => j !== i))}>
              {t("remove")}
            </Btn>
          </div>
          {b.type === "BLOCK_TYPE_LIST" ? (
            <div className="flex flex-col gap-2">
              {b.items.map((it, k) => (
                <div key={k} className="flex flex-wrap gap-2">
                  <input
                    placeholder={t("itemTitle")}
                    value={it.title}
                    onChange={(e) =>
                      set(i, {
                        items: b.items.map((x, j) =>
                          j === k ? { ...x, title: e.target.value } : x,
                        ),
                      })
                    }
                  />
                  <input
                    placeholder={t("itemText")}
                    className="flex-1"
                    value={it.text}
                    onChange={(e) =>
                      set(i, {
                        items: b.items.map((x, j) =>
                          j === k ? { ...x, text: e.target.value } : x,
                        ),
                      })
                    }
                  />
                  <Btn
                    kind="danger"
                    onClick={() => set(i, { items: b.items.filter((_, j) => j !== k) })}
                  >
                    ×
                  </Btn>
                </div>
              ))}
              <div>
                <Btn onClick={() => set(i, { items: [...b.items, { title: "", text: "" }] })}>
                  {t("addItem")}
                </Btn>
              </div>
            </div>
          ) : (
            <textarea
              rows={b.type === "BLOCK_TYPE_TEXT" ? 4 : 2}
              className="w-full"
              value={b.text}
              onChange={(e) => set(i, { text: e.target.value })}
              required
            />
          )}
        </div>
      ))}
      <div className="flex flex-wrap gap-2">
        {BLOCK_TYPES.map((bt) => (
          <Btn key={bt} onClick={() => onChange([...blocks, { type: bt, text: "", items: [] }])}>
            + {t(bt)}
          </Btn>
        ))}
      </div>
    </div>
  );
}
