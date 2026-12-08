"use client";

import { useTranslations } from "next-intl";
import { Link, useRouter } from "@/i18n/navigation";
import { call } from "@/lib/api";
import { getPasskey } from "@/lib/webauthn";
import { Btn, Card, ErrorText, useAction } from "@/components/ui";

type Ceremony = { ceremony: string; options: { publicKey: Record<string, unknown> } };

export default function SignInPage() {
  const t = useTranslations("signIn");
  const router = useRouter();
  const { busy, error, run } = useAction();

  const signIn = () =>
    run(async () => {
      const c = await call<Ceremony>("POST", "auth/login/begin");
      const credential = await getPasskey(c.options);
      await call("POST", "auth/login/finish", { ceremony: c.ceremony, credential });
      router.replace("/");
    });

  return (
    <main className="mx-auto mt-24 max-w-md p-4">
      <Card title={t("title")}>
        <p className="mb-4 text-sm text-muted">{t("hint")}</p>
        <Btn kind="primary" onClick={signIn} disabled={busy}>
          {t("button")}
        </Btn>
        <ErrorText error={error} />
        <p className="mt-4 text-sm">
          <Link href="/enroll">{t("enrollLink")}</Link>
        </p>
      </Card>
    </main>
  );
}
