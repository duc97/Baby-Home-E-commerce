"use client";

import { useState } from "react";
import { useParams } from "next/navigation";
import { useLocale, useTranslations } from "next-intl";
import { api } from "@/lib/api";
import { lines, vnd, when } from "@/lib/format";
import { voucherValue, type Voucher } from "@/lib/promotion";
import { Btn, Card, ErrorText, Field, useAction, useLoad } from "@/components/ui";
import type { VoucherWrite } from "@/lib/wire";

export default function VoucherPage() {
  const t = useTranslations("vouchers");
  const locale = useLocale();
  const { id } = useParams<{ id: string }>();
  const path = `promotions/vouchers/${encodeURIComponent(id)}`;
  const v = useLoad(() => api<{ voucher: Voucher }>("GET", path), id);
  const act = useAction();
  const [limit, setLimit] = useState(0);
  const [phones, setPhones] = useState("");
  const [result, setResult] = useState<{ changed: number; unmatched: number } | null>(null);
  const voucher = v.data?.voucher;

  const [requested, setRequested] = useState(false); // the raised limit was filed for a second admin
  const update = (rest: string, body: VoucherWrite) =>
    act.run(async () => {
      const r = await api<{ voucher: Voucher }>("POST", path + rest, body);
      setRequested(!!r.voucher.pendingId);
      if (!r.voucher.pendingId) v.setData(r);
    });
  const assign = (rest: string) =>
    act.run(async () => {
      setResult(await api("POST", `${path}/assignments${rest}`, { phones: lines(phones) }));
      v.reload();
    });

  return (
    <div>
      <h1>{voucher?.code ?? id}</h1>
      <ErrorText error={v.error || act.error} />
      {requested && <p className="mb-3 text-sm">{t("requested")}</p>}
      {voucher && (
        <>
          <Card>
            <dl className="grid grid-cols-[12rem_1fr] gap-1 text-sm">
              <dt>{t("kind")}</dt>
              <dd>{voucher.kind}</dd>
              <dt>{t("value")}</dt>
              <dd>{voucherValue(voucher, (x) => vnd(x, locale))}</dd>
              <dt>{t("maxDiscountVnd")}</dt>
              <dd>{vnd(voucher.maxDiscountVnd, locale)}</dd>
              <dt>{t("minOrderTotalVnd")}</dt>
              <dd>{vnd(voucher.minOrderTotalVnd, locale)}</dd>
              <dt>{t("period")}</dt>
              <dd>
                {when(voucher.startsAt, locale)} → {when(voucher.endsAt, locale)}
              </dd>
              <dt>{t("used")}</dt>
              <dd>
                {voucher.usedCount}/{voucher.usageLimit || "∞"} · {t("perUserLimit")}:{" "}
                {voucher.perUserLimit}
              </dd>
              <dt>{t("public")}</dt>
              <dd>{voucher.isPublic ? t("yes") : t("privateN", { n: voucher.assignedCount })}</dd>
            </dl>
            <div className="mt-3">
              <Btn
                kind="danger"
                disabled={act.busy}
                onClick={() => confirm(t("confirmEnd")) && update("/end", {})}
              >
                {t("end")}
              </Btn>
            </div>
          </Card>
          {voucher.usageLimit > 0 && (
            <Card title={t("raiseLimit")}>
              <form
                className="flex items-end gap-3"
                onSubmit={(e) => {
                  e.preventDefault();
                  update("/usage-limit", { usageLimit: limit });
                }}
              >
                <Field label={t("usageLimit")}>
                  <input
                    type="number"
                    min={voucher.usageLimit}
                    value={limit || voucher.usageLimit}
                    onChange={(e) => setLimit(Number(e.target.value))}
                  />
                </Field>
                <Btn type="submit" disabled={act.busy}>
                  {t("save")}
                </Btn>
              </form>
            </Card>
          )}
          {!voucher.isPublic && (
            <Card title={t("assignTitle")}>
              <Field label={t("phones")}>
                <textarea
                  rows={4}
                  value={phones}
                  onChange={(e) => setPhones(e.target.value)}
                  className="w-96"
                />
              </Field>
              <div className="mt-2 flex gap-3">
                <Btn kind="primary" disabled={act.busy} onClick={() => assign("")}>
                  {t("assign")}
                </Btn>
                <Btn kind="danger" disabled={act.busy} onClick={() => assign("/remove")}>
                  {t("unassign")}
                </Btn>
              </div>
              {result && (
                <p className="mt-2 text-sm">
                  {t("assignResult", { n: result.changed })}
                  {result.unmatched > 0 && ` ${t("unmatched", { n: result.unmatched })}`}
                </p>
              )}
            </Card>
          )}
        </>
      )}
    </div>
  );
}
