"use client";

import { useCallback, useEffect, useRef, useState, type FormEvent } from "react";
import Script from "next/script";
import { useLocale, useTranslations } from "next-intl";
import { Link, useRouter } from "@/i18n/navigation";
import { Button } from "@/components/ui/Button";
import {
  NAME_MAX,
  PASSWORD_MAX,
  PASSWORD_MIN,
  requestOtp,
  TERMS_VERSION,
  validName,
  validPassword,
  verifyOtp,
  type AuthMode,
  type AuthResult,
} from "@/lib/auth";

// Cloudflare's documented always-passes key, public by design; only dev may fall back to it.
const DEV_SITE_KEY = "1x00000000000000000000AA";
const SITE_KEY =
  process.env.NEXT_PUBLIC_TURNSTILE_SITE_KEY ||
  (process.env.NODE_ENV === "production" ? "" : DEV_SITE_KEY);

interface Turnstile {
  render(el: HTMLElement, opts: Record<string, unknown>): string;
  reset(id: string): void;
  remove(id: string): void;
}
declare global {
  interface Window {
    turnstile?: Turnstile;
  }
}

// Codes the gateway's auth endpoints answer with that have their own message.
const KNOWN_ERRORS = new Set([
  "INVALID_REQUEST",
  "RATE_LIMITED",
  "CAPTCHA_FAILED",
  "INVALID_OTP",
  "OTP_EXPIRED",
  "ACCOUNT_LOCKED",
  "TRY_LATER",
  "POLICY_OUTDATED",
  "ACCOUNT_EXISTS",
  "INVALID_CREDENTIALS",
  "WEAK_PASSWORD",
]);

type Step = { kind: "phone" } | { kind: "code"; requestId: string };

const VERIFY_LABEL = { login: "verify", signup: "verifySignup", reset: "verifyReset" } as const;

type Page = "/login" | "/forgot-password";

// The page offered next to an error that points the shopper elsewhere.
const WRONG_PAGE: Record<string, Page> = {
  ACCOUNT_EXISTS: "/login",
  INVALID_CREDENTIALS: "/forgot-password",
};

/** The form of the sign-in, sign-up and password-reset pages: `mode` decides what the code opens. */
export function AuthForm({ mode }: { mode: AuthMode }) {
  const t = useTranslations("LoginPage");
  const locale = useLocale();
  const router = useRouter();
  const [step, setStep] = useState<Step>({ kind: "phone" });
  const [phone, setPhone] = useState("");
  const [name, setName] = useState("");
  const [password, setPassword] = useState("");
  const [otp, setOtp] = useState("");
  const [captcha, setCaptcha] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [otherPage, setOtherPage] = useState<Page | null>(null);
  const [agreed, setAgreed] = useState(false);
  const [scriptReady, setScriptReady] = useState(false);
  const widgetEl = useRef<HTMLDivElement>(null);
  const widgetId = useRef<string | null>(null);

  // The widget lives only on the phone step; a token is single-use, so every send gets a new one.
  useEffect(() => {
    const ts = window.turnstile;
    if (step.kind !== "phone" || !scriptReady || !ts || !widgetEl.current || !SITE_KEY) return;
    const id = ts.render(widgetEl.current, {
      sitekey: SITE_KEY,
      language: locale,
      callback: (token: string) => setCaptcha(token),
      "expired-callback": () => setCaptcha(""),
      "error-callback": () => setCaptcha(""),
    });
    widgetId.current = id;
    return () => {
      ts.remove(id);
      widgetId.current = null;
      setCaptcha("");
    };
  }, [step.kind, scriptReady, locale]);

  const showError = useCallback(
    (r: Extract<AuthResult<unknown>, { ok: false }>) => {
      const code = KNOWN_ERRORS.has(r.code) ? r.code : "UNAVAILABLE";
      setError(t(`errors.${code}`, { seconds: r.retryAfter ?? 60 }));
      setOtherPage(WRONG_PAGE[code] ?? null);
    },
    [t],
  );

  async function sendCode(e: FormEvent) {
    e.preventDefault();
    if (!captcha) return setError(t("captchaMissing"));
    setBusy(true);
    setError("");
    setOtherPage(null);
    const r = await requestOtp(phone, captcha, mode, password);
    setCaptcha("");
    if (widgetId.current) window.turnstile?.reset(widgetId.current);
    setBusy(false);
    if (!r.ok) return showError(r);
    setOtp("");
    setStep({ kind: "code", requestId: r.data.requestId });
  }

  async function verify(e: FormEvent) {
    e.preventDefault();
    if (step.kind !== "code") return;
    setBusy(true);
    setError("");
    setOtherPage(null);
    const r = await verifyOtp(step.requestId, phone, otp, mode, { fullName: name, password });
    setBusy(false);
    if (r.ok) {
      setPassword("");
      return router.replace(mode === "reset" ? "/login?reset=1" : "/account");
    }
    showError(r);
    if (r.code === "OTP_EXPIRED") setStep({ kind: "phone" });
  }

  const stepOneValid =
    mode === "login"
      ? password !== ""
      : mode === "signup"
        ? validName(name) && validPassword(password) && agreed
        : true;

  const input =
    "w-full rounded-pill border border-border bg-white px-[18px] py-3 text-[15px] text-ink outline-none focus:border-coral";

  return (
    <>
      <Script
        src="https://challenges.cloudflare.com/turnstile/v0/api.js?render=explicit"
        strategy="afterInteractive"
        onReady={() => setScriptReady(true)}
      />

      {step.kind === "phone" ? (
        <form onSubmit={sendCode} className="flex flex-col gap-4" noValidate>
          <label className="flex flex-col gap-2 text-sm font-bold text-label">
            {t("phoneLabel")}
            <input
              type="tel"
              name="phone"
              autoComplete="tel"
              inputMode="tel"
              required
              value={phone}
              onChange={(e) => setPhone(e.target.value)}
              placeholder={t("phonePlaceholder")}
              className={input}
            />
          </label>
          {mode === "signup" && (
            <label className="flex flex-col gap-2 text-sm font-bold text-label">
              {t("nameLabel")}
              <input
                type="text"
                name="name"
                autoComplete="name"
                required
                maxLength={NAME_MAX}
                value={name}
                onChange={(e) => setName(e.target.value)}
                className={input}
              />
            </label>
          )}
          {mode !== "reset" && (
            <label className="flex flex-col gap-2 text-sm font-bold text-label">
              {t("passwordLabel")}
              <input
                type="password"
                name="password"
                autoComplete={mode === "signup" ? "new-password" : "current-password"}
                required
                maxLength={PASSWORD_MAX}
                value={password}
                onChange={(e) => setPassword(e.target.value)}
                className={input}
              />
              {mode === "signup" && (
                <span className="text-[13px] font-normal text-muted-3">
                  {t("passwordHint", { min: PASSWORD_MIN })}
                </span>
              )}
            </label>
          )}
          {mode === "signup" && (
            <label className="flex items-start gap-2.5 text-[13px] leading-[1.6] text-muted-3">
              <input
                type="checkbox"
                checked={agreed}
                onChange={(e) => setAgreed(e.target.checked)}
                className="mt-1 size-4 shrink-0 accent-coral"
              />
              <span>
                {t("agree", { version: TERMS_VERSION })}{" "}
                <Link href="/terms" target="_blank" className="underline">
                  {t("termsLink")}
                </Link>
              </span>
            </label>
          )}
          <div ref={widgetEl} className="min-h-[65px]" />
          <Button type="submit" block disabled={busy || !phone.trim() || !stepOneValid}>
            {busy ? t("sending") : t("sendCode")}
          </Button>
        </form>
      ) : (
        <form onSubmit={verify} className="flex flex-col gap-4">
          <p className="text-[15px] text-muted-2">{t("codeSentTo", { phone })}</p>
          <label className="flex flex-col gap-2 text-sm font-bold text-label">
            {t("codeLabel")}
            <input
              type="text"
              name="otp"
              autoComplete="one-time-code"
              inputMode="numeric"
              pattern="[0-9]{6}"
              maxLength={6}
              required
              autoFocus
              value={otp}
              onChange={(e) => setOtp(e.target.value.replace(/\D/g, ""))}
              className={`${input} tracking-[0.4em]`}
            />
          </label>
          {mode === "reset" && (
            <label className="flex flex-col gap-2 text-sm font-bold text-label">
              {t("newPasswordLabel")}
              <input
                type="password"
                name="new-password"
                autoComplete="new-password"
                required
                maxLength={PASSWORD_MAX}
                value={password}
                onChange={(e) => setPassword(e.target.value)}
                className={input}
              />
              <span className="text-[13px] font-normal text-muted-3">
                {t("passwordHint", { min: PASSWORD_MIN })}
              </span>
            </label>
          )}
          {/* The terms version sent is this text's (B4.5b). Sign-up asked for a tick on the phone step; a login re-accepts by signing in. */}
          {mode === "login" && (
            <p className="text-[13px] leading-[1.6] text-muted-3">
              {t("terms", { version: TERMS_VERSION })}{" "}
              <Link href="/terms" target="_blank" className="underline">
                {t("termsLink")}
              </Link>
            </p>
          )}
          <Button
            type="submit"
            block
            disabled={busy || otp.length !== 6 || (mode === "reset" && !validPassword(password))}
          >
            {busy ? t("verifying") : t(VERIFY_LABEL[mode])}
          </Button>
          <Button
            type="button"
            variant="plain"
            size="sm"
            onClick={() => {
              setError("");
              setStep({ kind: "phone" });
            }}
          >
            {t("changePhone")}
          </Button>
        </form>
      )}

      <p
        role="alert"
        aria-live="assertive"
        className="mt-4 min-h-[1.5em] text-sm font-semibold text-coral-dark"
      >
        {error}{" "}
        {otherPage && (
          <Link href={otherPage} className="underline">
            {t(otherPage === "/login" ? "goLogin" : "goForgot")}
          </Link>
        )}
      </p>
    </>
  );
}
