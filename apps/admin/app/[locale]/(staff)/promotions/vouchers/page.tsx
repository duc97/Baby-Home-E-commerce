"use client";

import { useState } from "react";
import { useLocale, useTranslations } from "next-intl";
import { Link, useRouter } from "@/i18n/navigation";
import { api } from "@/lib/api";
import { newId, toTimestamp, vnd, when } from "@/lib/format";
import { voucherValue, type Voucher, type VoucherApproval } from "@/lib/promotion";
import { Btn, Card, ErrorText, Field, useAction, useLoad } from "@/components/ui";
import type { CreateVoucherRequestJson } from "@/lib/gen/order/v1/admin_pb";

const STATUSES = ["", "scheduled", "active", "ended"] as const;

export default function VouchersPage() {
  const t = useTranslations("vouchers");
  const locale = useLocale();
  const router = useRouter();
  const [status, setStatus] = useState<(typeof STATUSES)[number]>("");
  const [pages, setPages] = useState([""]); // page tokens; the last is the page shown
  const token = pages[pages.length - 1];
  const list = useLoad(
    () =>
      api<{ vouchers: Voucher[]; nextPageToken: string }>(
        "GET",
        `promotions/vouchers?status=${status}&pageToken=${encodeURIComponent(token)}`,
      ),
    `${status}/${token}`,
  );
  const find = useAction();
  const [code, setCode] = useState("");
  const approvals = useLoad(
    () => api<{ approvals: VoucherApproval[] }>("GET", "promotions/voucher-approvals"),
    "approvals",
  );
  const [requested, setRequested] = useState(false); // the last create was filed for a second admin
  const decide = (id: string, action: "approve" | "reject") =>
    find.run(async () => {
      await api("POST", `promotions/voucher-approvals/${encodeURIComponent(id)}/${action}`);
      setRequested(false);
      approvals.reload();
      list.reload();
    });

  return (
    <div>
      <h1>{t("title")}</h1>
      <ErrorText error={list.error || approvals.error || find.error} />
      {requested && <p className="mb-3 text-sm">{t("requested")}</p>}
      {!!approvals.data?.approvals.length && (
        <Card title={t("pendingTitle")}>
          <table>
            <tbody>
              {approvals.data.approvals.map((a) => (
                <tr key={a.id}>
                  <td>
                    {a.action === "voucher.create"
                      ? `${a.voucher.code} · ${voucherValue(a.voucher, (x) => vnd(x, locale))}`
                      : t("raiseLimit", { id: a.voucherId })}
                    {" · "}
                    {a.voucher.usageLimit || t("unlimited")}
                    <div className="font-mono text-xs text-muted">
                      {t("requestedBy")} {a.requestedBy} · {when(a.expiresAt, locale)}
                    </div>
                  </td>
                  <td>
                    <Btn
                      kind="primary"
                      disabled={find.busy}
                      onClick={() => decide(a.id, "approve")}
                    >
                      {t("approve")}
                    </Btn>{" "}
                    <Btn kind="danger" disabled={find.busy} onClick={() => decide(a.id, "reject")}>
                      {t("reject")}
                    </Btn>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </Card>
      )}
      <Card>
        <div className="flex flex-wrap items-end gap-3">
          <Field label={t("status")}>
            <select
              value={status}
              onChange={(e) => {
                setStatus(e.target.value as typeof status);
                setPages([""]);
              }}
            >
              {STATUSES.map((s) => (
                <option key={s} value={s}>
                  {t(`status_${s || "all"}`)}
                </option>
              ))}
            </select>
          </Field>
          <form
            className="flex items-end gap-2"
            onSubmit={(e) => {
              e.preventDefault();
              find.run(async () => {
                const r = await api<{ voucher: Voucher }>(
                  "GET",
                  `promotions/vouchers?code=${encodeURIComponent(code.trim())}`,
                );
                router.push(`/promotions/vouchers/${r.voucher.id}`);
              });
            }}
          >
            <Field label={t("findByCode")}>
              <input value={code} onChange={(e) => setCode(e.target.value)} required />
            </Field>
            <Btn type="submit" disabled={find.busy}>
              {t("find")}
            </Btn>
          </form>
        </div>
        <table className="mt-3">
          <thead>
            <tr>
              <th>{t("code")}</th>
              <th>{t("kind")}</th>
              <th>{t("value")}</th>
              <th>{t("period")}</th>
              <th>{t("used")}</th>
              <th>{t("public")}</th>
            </tr>
          </thead>
          <tbody>
            {list.data?.vouchers.map((v) => (
              <tr key={v.id}>
                <td>
                  <Link href={`/promotions/vouchers/${v.id}`}>{v.code}</Link>
                </td>
                <td>{v.kind}</td>
                <td>{voucherValue(v, (x) => vnd(x, locale))}</td>
                <td className="text-sm">
                  {when(v.startsAt, locale)} → {when(v.endsAt, locale)}
                </td>
                <td>
                  {v.usedCount}/{v.usageLimit || "∞"}
                </td>
                <td>{v.isPublic ? t("yes") : t("privateN", { n: v.assignedCount })}</td>
              </tr>
            ))}
          </tbody>
        </table>
        <div className="mt-3 flex gap-2">
          {pages.length > 1 && <Btn onClick={() => setPages(pages.slice(0, -1))}>{t("prev")}</Btn>}
          {list.data?.nextPageToken && (
            <Btn onClick={() => setPages([...pages, list.data!.nextPageToken])}>{t("next")}</Btn>
          )}
        </div>
      </Card>
      <NewVoucher
        onCreated={(v) => {
          if (!v.pendingId) return router.push(`/promotions/vouchers/${v.id}`);
          setRequested(true);
          approvals.reload();
        }}
      />
    </div>
  );
}

function NewVoucher({ onCreated }: { onCreated: (v: Voucher) => void }) {
  const t = useTranslations("vouchers");
  const act = useAction();
  const [id] = useState(newId); // the same id on a retry: a resent create changes nothing
  const [s, setS] = useState({
    code: "",
    kind: "FIXED",
    value: 0, // VND, or the percent for PERCENT
    maxDiscountVnd: 0,
    minOrderTotalVnd: 0,
    startsAt: "",
    endsAt: "",
    usageLimit: 0,
    perUserLimit: 1,
    isPublic: true,
  });
  const num = (
    k: "value" | "maxDiscountVnd" | "minOrderTotalVnd" | "usageLimit" | "perUserLimit",
  ) => (
    <Field key={k} label={t(k)}>
      <input
        type="number"
        min={0}
        step={k === "value" && s.kind === "PERCENT" ? 0.01 : 1}
        value={s[k] as number}
        onChange={(e) => setS({ ...s, [k]: Number(e.target.value) })}
        className="w-36"
      />
    </Field>
  );
  return (
    <Card title={t("newTitle")}>
      <ErrorText error={act.error} />
      <form
        className="flex flex-wrap items-end gap-3"
        onSubmit={(e) => {
          e.preventDefault();
          act.run(async () => {
            const r = await api<{ voucher: Voucher }>("POST", "promotions/vouchers", {
              ...s,
              id,
              // int64 travels as a string (proto3 JSON), as the generated request type requires.
              value: String(s.kind === "PERCENT" ? Math.round(s.value * 100) : s.value),
              maxDiscountVnd: String(s.maxDiscountVnd),
              minOrderTotalVnd: String(s.minOrderTotalVnd),
              startsAt: toTimestamp(s.startsAt),
              endsAt: toTimestamp(s.endsAt),
            } satisfies CreateVoucherRequestJson);
            onCreated(r.voucher);
          });
        }}
      >
        <Field label={t("code")}>
          <input value={s.code} onChange={(e) => setS({ ...s, code: e.target.value })} required />
        </Field>
        <Field label={t("kind")}>
          <select value={s.kind} onChange={(e) => setS({ ...s, kind: e.target.value })}>
            <option>FIXED</option>
            <option>PERCENT</option>
          </select>
        </Field>
        {num("value")}
        {s.kind === "PERCENT" && num("maxDiscountVnd")}
        {num("minOrderTotalVnd")}
        <Field label={t("startsAt")}>
          <input
            type="datetime-local"
            value={s.startsAt}
            onChange={(e) => setS({ ...s, startsAt: e.target.value })}
            required
          />
        </Field>
        <Field label={t("endsAt")}>
          <input
            type="datetime-local"
            value={s.endsAt}
            onChange={(e) => setS({ ...s, endsAt: e.target.value })}
            required
          />
        </Field>
        {num("usageLimit")}
        {num("perUserLimit")}
        <label className="flex items-center gap-1 text-sm">
          <input
            type="checkbox"
            checked={s.isPublic}
            onChange={(e) => setS({ ...s, isPublic: e.target.checked })}
          />
          {t("public")}
        </label>
        <Btn kind="primary" type="submit" disabled={act.busy}>
          {t("create")}
        </Btn>
      </form>
      <p className="mt-2 text-xs text-muted">{t("newHint")}</p>
    </Card>
  );
}
