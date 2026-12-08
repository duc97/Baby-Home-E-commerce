"use client";

import { useState } from "react";
import { useLocale, useTranslations } from "next-intl";
import { api } from "@/lib/api";
import { when } from "@/lib/format";
import { Btn, Card, ErrorText, Field, useAction, useLoad } from "@/components/ui";

type Member = {
  userId: string;
  maskedPhone: string;
  roles: { role: string; grantedAt: string }[];
  passkeys: number;
};

type Contact = { phone: string; fullName: string };

type Approval = {
  id: string;
  action: string;
  targetUserId: string;
  role: string;
  requestedBy: string;
  expiresAt: string;
};

type Requested = { pendingId?: string };

const ROLES = ["ADMIN", "CONTENT_EDITOR", "SUPPORT"];

export default function StaffPage() {
  const t = useTranslations("staff");
  const locale = useLocale();
  const list = useLoad(() => api<Member[]>("GET", "staff"), "staff");
  const approvals = useLoad(() => api<Approval[]>("GET", "staff/approvals"), "approvals");
  const act = useAction();
  const [requested, setRequested] = useState(false); // the last change was filed for a second admin
  const [phone, setPhone] = useState("");
  // Full contacts the admin asked for, one at a time: each reveal is an audited read.
  const [revealed, setRevealed] = useState<Record<string, Contact>>({});
  const [role, setRole] = useState(ROLES[0]);
  const [code, setCode] = useState<{ enrollCode: string; expiresAt: string } | null>(null);

  // A change to ADMIN, or an enrollment code, is only filed: another admin approves it below.
  const filed = (r: Requested) => {
    setRequested(!!r.pendingId);
    approvals.reload();
    list.reload();
  };
  const grant = () =>
    act.run(async () => {
      filed(await api<Requested>("POST", "staff/roles/grant", { phone: phone.trim(), role }));
      setPhone("");
    });
  const reveal = (userId: string) =>
    act.run(async () => {
      const c = await api<Contact>("POST", `staff/${encodeURIComponent(userId)}/contact`);
      setRevealed((r) => ({ ...r, [userId]: c }));
    });
  const revoke = (userId: string, r: string) =>
    confirm(t("confirmRevoke", { role: r })) &&
    act.run(async () => {
      filed(await api<Requested>("POST", "staff/roles/revoke", { userId, role: r }));
    });
  const enroll = (userId: string) =>
    act.run(async () => filed(await api<Requested>("POST", "staff/enroll-code", { userId })));
  const approve = (id: string) =>
    act.run(async () => {
      const c = await api<{ enrollCode?: string; expiresAt: string }>(
        "POST",
        `staff/approvals/${encodeURIComponent(id)}/approve`,
      );
      if (c.enrollCode) setCode({ enrollCode: c.enrollCode, expiresAt: c.expiresAt });
      filed({});
    });
  const reject = (id: string) =>
    act.run(async () => {
      await api("POST", `staff/approvals/${encodeURIComponent(id)}/reject`);
      filed({});
    });

  return (
    <div>
      <h1>{t("title")}</h1>
      <p className="mb-3 text-sm text-muted">{t("approvalHint")}</p>
      <ErrorText error={list.error || approvals.error || act.error} />
      {requested && <p className="mb-3 text-sm">{t("requested")}</p>}
      {code && (
        <Card title={t("codeTitle")}>
          <p className="font-mono text-lg">{code.enrollCode}</p>
          <p className="text-sm text-muted">
            {t("codeHint", { expires: when(code.expiresAt, locale) })}
          </p>
          <Btn onClick={() => setCode(null)}>{t("hideCode")}</Btn>
        </Card>
      )}
      {!!approvals.data?.length && (
        <Card title={t("pendingTitle")}>
          <table>
            <tbody>
              {approvals.data.map((a) => (
                <tr key={a.id}>
                  <td>
                    {a.action} {a.role}
                    <div className="font-mono text-xs text-muted">
                      {a.targetUserId} · {t("requestedBy")} {a.requestedBy} ·{" "}
                      {when(a.expiresAt, locale)}
                    </div>
                  </td>
                  <td>
                    <Btn kind="primary" disabled={act.busy} onClick={() => approve(a.id)}>
                      {t("approve")}
                    </Btn>{" "}
                    <Btn kind="danger" disabled={act.busy} onClick={() => reject(a.id)}>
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
        <table>
          <thead>
            <tr>
              <th>{t("name")}</th>
              <th>{t("phone")}</th>
              <th>{t("roles")}</th>
              <th>{t("passkeys")}</th>
              <th />
            </tr>
          </thead>
          <tbody>
            {list.data?.map((m) => (
              <tr key={m.userId}>
                <td>
                  {revealed[m.userId]?.fullName || "—"}
                  <div className="font-mono text-xs text-muted">{m.userId}</div>
                </td>
                <td>
                  {revealed[m.userId]?.phone ?? m.maskedPhone}{" "}
                  {!revealed[m.userId] && (
                    <Btn disabled={act.busy} onClick={() => reveal(m.userId)}>
                      {t("reveal")}
                    </Btn>
                  )}
                </td>
                <td>
                  {m.roles.map((r) => (
                    <div key={r.role} className="flex items-center gap-2">
                      <span>
                        {r.role}{" "}
                        <span className="text-xs text-muted">{when(r.grantedAt, locale)}</span>
                      </span>
                      <Btn
                        kind="danger"
                        disabled={act.busy}
                        onClick={() => revoke(m.userId, r.role)}
                      >
                        {t("revoke")}
                      </Btn>
                    </div>
                  ))}
                </td>
                <td>{m.passkeys}</td>
                <td>
                  <Btn disabled={act.busy} onClick={() => enroll(m.userId)}>
                    {t("issueCode")}
                  </Btn>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </Card>
      <Card title={t("grantTitle")}>
        <form
          className="flex flex-wrap items-end gap-3"
          onSubmit={(e) => {
            e.preventDefault();
            grant();
          }}
        >
          <Field label={t("phone")}>
            <input
              value={phone}
              onChange={(e) => setPhone(e.target.value)}
              required
              inputMode="tel"
            />
          </Field>
          <Field label={t("role")}>
            <select value={role} onChange={(e) => setRole(e.target.value)}>
              {ROLES.map((r) => (
                <option key={r}>{r}</option>
              ))}
            </select>
          </Field>
          <Btn kind="primary" type="submit" disabled={act.busy}>
            {t("grant")}
          </Btn>
        </form>
      </Card>
    </div>
  );
}
