"use client";

import { useState } from "react";
import { useTranslations } from "next-intl";
import { Link } from "@/i18n/navigation";
import { call } from "@/lib/api";
import { createPasskey } from "@/lib/webauthn";
import { Btn, Card, ErrorText, Field, useAction } from "@/components/ui";

type Ceremony = { ceremony: string; options: { publicKey: Record<string, unknown> } };

/** Passkey enrollment: the code an admin issued → an OTP is sent to the account's phone → passkey. */
export default function EnrollPage() {
  const t = useTranslations("enroll");
  const [code, setCode] = useState("");
  const [otp, setOtp] = useState("");
  const [ceremony, setCeremony] = useState<Ceremony | null>(null);
  const [done, setDone] = useState(false);
  const { busy, error, run } = useAction();

  const begin = () =>
    run(async () =>
      setCeremony(await call<Ceremony>("POST", "auth/register/begin", { enrollCode: code.trim() })),
    );

  const finish = () =>
    run(async () => {
      if (!ceremony) return;
      try {
        const credential = await createPasskey(ceremony.options);
        await call("POST", "auth/register/finish", {
          ceremony: ceremony.ceremony,
          otp: otp.trim(),
          credential,
        });
        setDone(true);
      } catch (e) {
        setCeremony(null); // the ceremony is spent by any finish: start again with the code (a new OTP)
        setOtp("");
        throw e;
      }
    });

  return (
    <main className="mx-auto mt-24 max-w-md p-4">
      <Card title={t("title")}>
        {done ? (
          <p>
            {t("done")} <Link href="/sign-in">{t("signIn")}</Link>
          </p>
        ) : !ceremony ? (
          <form
            className="flex flex-col gap-3"
            onSubmit={(e) => {
              e.preventDefault();
              begin();
            }}
          >
            <Field label={t("code")}>
              <input
                value={code}
                onChange={(e) => setCode(e.target.value)}
                required
                autoComplete="off"
              />
            </Field>
            <Btn kind="primary" type="submit" disabled={busy}>
              {t("sendOtp")}
            </Btn>
          </form>
        ) : (
          <form
            className="flex flex-col gap-3"
            onSubmit={(e) => {
              e.preventDefault();
              finish();
            }}
          >
            <p className="text-sm text-muted">{t("otpSent")}</p>
            <Field label={t("otp")}>
              <input
                value={otp}
                onChange={(e) => setOtp(e.target.value)}
                required
                inputMode="numeric"
                autoComplete="one-time-code"
              />
            </Field>
            <Btn kind="primary" type="submit" disabled={busy}>
              {t("create")}
            </Btn>
          </form>
        )}
        <ErrorText error={error} />
      </Card>
    </main>
  );
}
