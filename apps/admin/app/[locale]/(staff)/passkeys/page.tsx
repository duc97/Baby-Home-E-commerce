"use client";

import { useLocale, useTranslations } from "next-intl";
import { api, call, goToSignIn } from "@/lib/api";
import { when } from "@/lib/format";
import { Btn, Card, ErrorText, useAction, useLoad } from "@/components/ui";

type Passkey = {
  id: string;
  createdAt: string;
  lastUsedAt: string | null;
  backupEligible: boolean;
  backupState: boolean;
};

// The signed-in account's own passkeys (docs/admin-security-plan.html P4). The server refuses to revoke the last one.
export default function PasskeysPage() {
  const t = useTranslations("passkeys");
  const locale = useLocale();
  const list = useLoad(() => api<Passkey[]>("GET", "passkeys"), "passkeys");
  const act = useAction();
  const revoke = (id: string) =>
    act.run(async () => {
      await api("POST", `passkeys/${encodeURIComponent(id)}/revoke`);
      list.reload();
    });

  // Ends this person's sessions everywhere (P5), then clears this browser's cookies.
  const logoutAll = () =>
    act.run(async () => {
      await api("POST", "sessions/end");
      await call("POST", "auth/logout");
      goToSignIn();
    });

  return (
    <main className="p-8">
      <h1 className="mb-4 font-heading text-2xl font-bold">{t("title")}</h1>
      <p className="mb-3 text-sm text-muted">{t("hint")}</p>
      <ErrorText error={list.error || act.error} />
      {list.data && list.data.length < 2 && <p className="mb-3 text-sm">{t("addAnother")}</p>}
      <Card>
        <table>
          <thead>
            <tr>
              <th>{t("created")}</th>
              <th>{t("lastUsed")}</th>
              <th>{t("kind")}</th>
              <th />
            </tr>
          </thead>
          <tbody>
            {list.data?.map((k) => (
              <tr key={k.id}>
                <td>{when(k.createdAt, locale)}</td>
                <td>{k.lastUsedAt ? when(k.lastUsedAt, locale) : "—"}</td>
                <td>{k.backupEligible ? t("synced") : t("deviceBound")}</td>
                <td>
                  <Btn kind="danger" disabled={act.busy} onClick={() => revoke(k.id)}>
                    {t("revoke")}
                  </Btn>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </Card>
      <h2 className="mb-2 mt-6 font-heading text-lg font-bold">{t("sessionsTitle")}</h2>
      <p className="mb-3 text-sm text-muted">{t("sessionsHint")}</p>
      <Btn kind="danger" disabled={act.busy} onClick={logoutAll}>
        {t("logoutAll")}
      </Btn>
    </main>
  );
}
