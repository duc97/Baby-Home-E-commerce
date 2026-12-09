"use client";

import { useState } from "react";
import { useTranslations } from "next-intl";
import type { ConsentPurpose } from "@nhabe/api-client";
import { useRouter } from "@/i18n/navigation";
import { Button } from "@/components/ui/Button";
import {
  DeleteAccountMutation,
  RequestAccountDeletionOtpMutation,
  SetConsentMutation,
} from "@/lib/api/queries";
import { signOut, TERMS_VERSION } from "@/lib/auth";
import { gql } from "@/lib/gql";
import {
  ErrorText,
  KNOWN_ERRORS,
  Panel,
  Switch,
  errorCode,
  refused,
  inputClass,
  type Profile,
} from "./shared";

// The consent texts share the terms' version until each purpose gets its own text.
const POLICY_VERSION = TERMS_VERSION;
const PURPOSES: ConsentPurpose[] = ["PERSONALIZATION", "MARKETING", "CHILD_DATA"];

export function PrivacyTab({ profile, reload }: { profile: Profile; reload: () => Promise<void> }) {
  const t = useTranslations("AccountDashboard");
  const router = useRouter();
  const [error, setError] = useState<string | null>(null);
  const [deletion, setDeletion] = useState<{ requestId: string } | null>(null);
  const [otp, setOtp] = useState("");
  const [busy, setBusy] = useState(false);

  const granted = (p: ConsentPurpose) =>
    profile.consents.find((c) => c.purpose === p)?.granted ?? false;

  async function setConsent(purpose: ConsentPurpose, on: boolean) {
    // Withdrawing CHILD_DATA deletes every child profile (B4.5b): say so first.
    if (purpose === "CHILD_DATA" && !on && !window.confirm(t("childDataWithdrawConfirm"))) return;
    try {
      refused(
        (await gql(SetConsentMutation, { purpose, granted: on, policyVersion: POLICY_VERSION }))
          .setConsent,
      );
      setError(null);
      await reload();
    } catch (e) {
      setError(errorCode(e));
    }
  }

  async function startDeletion() {
    if (!window.confirm(t("deleteConfirm"))) return;
    setBusy(true);
    try {
      const d = refused(
        (await gql(RequestAccountDeletionOtpMutation, {})).requestAccountDeletionOtp,
      );
      if (!d.requestId) throw new Error("no request id"); // a payload without a user error always has one
      setDeletion({ requestId: d.requestId });
      setError(null);
    } catch (e) {
      setError(errorCode(e));
    } finally {
      setBusy(false);
    }
  }

  async function confirmDeletion() {
    if (!deletion) return;
    setBusy(true);
    try {
      refused(
        (await gql(DeleteAccountMutation, { requestId: deletion.requestId, otp })).deleteAccount,
      );
      await signOut(); // the refresh token is gone already; this clears the cookies
      router.replace("/");
    } catch (e) {
      const code = errorCode(e);
      setError(code);
      if (code === "OTP_EXPIRED") setDeletion(null);
    } finally {
      setBusy(false);
    }
  }

  return (
    <div className="flex flex-col gap-5">
      {error && (
        <ErrorText>{t(`errors.${KNOWN_ERRORS.includes(error) ? error : "UNAVAILABLE"}`)}</ErrorText>
      )}

      <Panel title={t("consentTitle")}>
        <div className="flex flex-col gap-2.5">
          {PURPOSES.map((p) => (
            <div
              key={p}
              className="flex items-center justify-between gap-4 rounded-[20px] bg-cream px-4.5 py-3.5"
            >
              <div>
                <div className="text-[15px] font-bold text-ink">{t(`consent.${p}.title`)}</div>
                <div className="mt-0.5 text-[13px] font-semibold text-muted-2">
                  {t(`consent.${p}.desc`)}
                </div>
              </div>
              <Switch
                on={granted(p)}
                label={t(`consent.${p}.title`)}
                onChange={(on) => void setConsent(p, on)}
              />
            </div>
          ))}
        </div>
      </Panel>

      <Panel title={t("dataTitle")}>
        <p className="mb-4 text-sm text-muted-2">{t("exportDesc")}</p>
        {/* Same origin, so the browser sends the cookies and Sec-Fetch-Site: same-origin. */}
        <a href="/api/v1/me/export" download className="font-bold text-coral-text underline">
          {t("exportAction")}
        </a>
      </Panel>

      <Panel title={t("deleteTitle")}>
        <p className="mb-4 text-sm text-muted-2">{t("deleteDesc")}</p>
        {deletion ? (
          <div className="flex flex-wrap items-center gap-3">
            <input
              inputMode="numeric"
              autoComplete="one-time-code"
              maxLength={6}
              value={otp}
              onChange={(e) => setOtp(e.target.value.replace(/\D/g, ""))}
              aria-label={t("deleteOtp")}
              placeholder={t("deleteOtp")}
              className={`${inputClass} w-[160px] tracking-[0.3em]`}
            />
            <Button
              size="sm"
              disabled={busy || otp.length !== 6}
              onClick={() => void confirmDeletion()}
            >
              {t("deleteFinal")}
            </Button>
          </div>
        ) : (
          <Button variant="outline" size="sm" disabled={busy} onClick={() => void startDeletion()}>
            {t("deleteStart")}
          </Button>
        )}
      </Panel>
    </div>
  );
}
