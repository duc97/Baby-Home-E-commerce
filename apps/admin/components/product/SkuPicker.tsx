"use client";

import { useEffect, useState } from "react";
import { useTranslations } from "next-intl";
import { api } from "@/lib/api";
import type { SkuHit } from "@/lib/catalog";
import { Btn, useLoad } from "@/components/ui";

/** Picks a SKU by code, barcode or product name and reports its id ("" while none is chosen). */
export function SkuPicker({ onChange }: { onChange: (skuId: string) => void }) {
  const t = useTranslations("skuPicker");
  const [text, setText] = useState("");
  const [q, setQ] = useState(""); // text, once typing pauses
  const [picked, setPicked] = useState<SkuHit | null>(null);
  useEffect(() => {
    const timer = setTimeout(() => setQ(text.trim()), 300);
    return () => clearTimeout(timer);
  }, [text]);
  const found = useLoad(
    async () =>
      q
        ? (await api<{ skus: SkuHit[] }>("GET", `catalog/skus?q=${encodeURIComponent(q)}`)).skus
        : [],
    q,
  );

  if (picked) {
    return (
      <div className="flex items-center gap-2 text-sm">
        <span className="font-mono">{picked.skuCode}</span> · {picked.productName}
        <Btn
          onClick={() => {
            setPicked(null);
            onChange("");
          }}
        >
          {t("change")}
        </Btn>
      </div>
    );
  }
  return (
    <div className="relative">
      <input
        value={text}
        onChange={(e) => setText(e.target.value)}
        placeholder={t("search")}
        className="w-96"
      />
      {q && found.data && (
        <ul className="absolute z-10 mt-1 w-96 rounded-md border border-border bg-white text-sm shadow-md">
          {found.data.length === 0 && <li className="px-3 py-1 text-muted">{t("none")}</li>}
          {found.data.map((s) => (
            <li key={s.id}>
              <button
                type="button"
                className="w-full px-3 py-1 text-left hover:bg-cream"
                onClick={() => {
                  setPicked(s);
                  onChange(s.id);
                }}
              >
                <span className="font-mono">{s.skuCode}</span> · {s.productName}
              </button>
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}
