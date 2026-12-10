"use client";

import { useEffect, useId, useRef, useState } from "react";
import { useLocale, useTranslations } from "next-intl";
import type { Locale, ProductCardFragment } from "@nhabe/api-client";
import { Link, useRouter } from "@/i18n/navigation";
import { useFormatVnd } from "@/components/ui/Price";
import { ProductImage } from "@/components/ui/ProductImage";
import { SearchQuery } from "@/lib/api/queries";
import { gql } from "@/lib/gql";
import { SEARCH_MAX, SEARCH_MIN, searchQuery } from "@/lib/search-query";

const SUGGESTIONS = 6;
const DEBOUNCE_MS = 100;

function Suggestion({
  product,
  id,
  active,
  onPick,
}: {
  product: ProductCardFragment;
  id: string;
  active: boolean;
  onPick: () => void;
}) {
  const formatVnd = useFormatVnd();
  return (
    <li role="option" id={id} aria-selected={active}>
      <Link
        href={`/product/${product.slug}`}
        onClick={onPick}
        className={`flex items-center gap-3 px-3 py-2 ${active ? "bg-cream" : "hover:bg-cream"}`}
      >
        <span className="relative h-11 w-11 shrink-0 overflow-hidden rounded-lg bg-cream">
          <ProductImage src={product.images[0]} alt="" sizes="44px" />
        </span>
        <span className="min-w-0 flex-1">
          <span className="line-clamp-2 block text-[14px] font-semibold text-ink">
            {product.name}
          </span>
          <span className="text-[12px] text-muted-2">{product.brand.name}</span>
        </span>
        <span className="shrink-0 text-[14px] font-bold text-coral">
          {formatVnd(product.listingPrice)}
        </span>
      </Link>
    </li>
  );
}

/**
 * The header's search field. Without JavaScript it is a plain GET form to the search page; with it,
 * the first products matching what is typed are suggested under the field (the same `search` query
 * as the results page, cut to six).
 */
export function SearchBox() {
  const t = useTranslations("Header");
  const locale = useLocale();
  const router = useRouter();
  const listId = useId();
  const root = useRef<HTMLFormElement>(null);
  const [text, setText] = useState("");
  const [open, setOpen] = useState(false);
  const [active, setActive] = useState(-1); // -1: none, else the highlighted suggestion
  const [found, setFound] = useState<{ for: string; items: ProductCardFragment[] } | null>(null);

  const query = searchQuery(text);
  const items = query && found?.for === query ? found.items : null;

  useEffect(() => {
    if (!query) return;
    let live = true;
    const timer = setTimeout(() => {
      gql(SearchQuery, { locale: locale.toUpperCase() as Locale, query })
        .then((d) => live && setFound({ for: query, items: d.search.nodes.slice(0, SUGGESTIONS) }))
        .catch(() => live && setFound({ for: query, items: [] })); // the results page still works
    }, DEBOUNCE_MS);
    return () => {
      live = false;
      clearTimeout(timer);
    };
  }, [query, locale]);

  useEffect(() => {
    const away = (e: PointerEvent) => {
      if (!root.current?.contains(e.target as Node)) setOpen(false);
    };
    document.addEventListener("pointerdown", away);
    return () => document.removeEventListener("pointerdown", away);
  }, []);

  function onKeyDown(e: React.KeyboardEvent) {
    if (e.key === "Escape") return setOpen(false);
    if (!items?.length) return;
    if (e.key === "ArrowDown" || e.key === "ArrowUp") {
      e.preventDefault();
      setOpen(true);
      const next = active + (e.key === "ArrowDown" ? 1 : -1);
      setActive(next < -1 ? items.length - 1 : next >= items.length ? -1 : next);
    } else if (e.key === "Enter" && open && active >= 0) {
      e.preventDefault();
      setOpen(false);
      router.push(`/product/${items[active].slug}`);
    }
  }

  const showList = open && query !== null && items !== null;

  return (
    <form
      ref={root}
      role="search"
      action={`/${locale}/search`}
      method="get"
      className="relative flex min-w-[220px] flex-1 items-center gap-2.5 rounded-pill border border-border bg-white px-[18px] py-[11px] shadow-sm focus-within:border-coral"
    >
      <svg
        width="18"
        height="18"
        viewBox="0 0 24 24"
        fill="none"
        stroke="var(--color-icon)"
        strokeWidth="1.8"
        strokeLinecap="round"
      >
        <circle cx="11" cy="11" r="7" />
        <path d="M20 20l-3.2-3.2" />
      </svg>
      <input
        type="search"
        name="q"
        required
        minLength={SEARCH_MIN}
        maxLength={SEARCH_MAX}
        autoComplete="off"
        role="combobox"
        aria-expanded={showList}
        aria-controls={listId}
        aria-activedescendant={active >= 0 ? `${listId}-${active}` : undefined}
        aria-label={t("searchAria")}
        placeholder={t("searchPlaceholder")}
        value={text}
        onChange={(e) => {
          setText(e.target.value);
          setOpen(true);
          setActive(-1);
        }}
        onFocus={() => setOpen(true)}
        onKeyDown={onKeyDown}
        className="w-full border-none bg-transparent text-[15px] text-ink outline-none placeholder:text-muted-2"
      />
      {showList && (
        <div className="absolute inset-x-0 top-full z-50 mt-2 overflow-hidden rounded-lg border border-border bg-white shadow-hover">
          <ul id={listId} role="listbox" aria-label={t("searchSuggestions")}>
            {items.map((p, i) => (
              <Suggestion
                key={p.id}
                product={p}
                id={`${listId}-${i}`}
                active={i === active}
                onPick={() => setOpen(false)}
              />
            ))}
          </ul>
          {items.length === 0 ? (
            <p className="px-4 py-3 text-[14px] text-muted-2">{t("searchNone")}</p>
          ) : (
            <Link
              href={{ pathname: "/search", query: { q: query } }}
              onClick={() => setOpen(false)}
              className="block border-t border-border-4 px-4 py-2.5 text-center text-[13px] font-bold text-coral-text hover:bg-cream"
            >
              {t("searchAll")}
            </Link>
          )}
        </div>
      )}
    </form>
  );
}
