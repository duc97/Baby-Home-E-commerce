"use client";

import { useEffect, useState, type ButtonHTMLAttributes, type ReactNode } from "react";
import { useTranslations } from "next-intl";
import { ApiError } from "@/lib/api";
import { Link } from "@/i18n/navigation";

const kinds = {
  primary: "bg-coral text-white hover:bg-coral-dark",
  plain: "border border-border bg-white hover:bg-cream",
  danger: "border border-coral-text text-coral-text bg-white hover:bg-pink",
};

export function Btn({
  kind = "plain",
  className = "",
  type = "button",
  ...props
}: ButtonHTMLAttributes<HTMLButtonElement> & { kind?: keyof typeof kinds }) {
  return (
    <button
      type={type}
      className={`rounded-pill px-3 py-1 text-sm font-semibold ${kinds[kind]} ${className}`}
      {...props}
    />
  );
}

export function Field({ label, children }: { label: string; children: ReactNode }) {
  return (
    <label className="flex flex-col gap-1 text-sm">
      <span className="font-semibold text-label">{label}</span>
      {children}
    </label>
  );
}

export function Card({ title, children }: { title?: string; children: ReactNode }) {
  return (
    <section className="mb-4 rounded-md border border-border bg-white p-4 shadow-sm">
      {title && <h2 className="mt-0!">{title}</h2>}
      {children}
    </section>
  );
}

/** An API failure in words: the known codes from messages, else the gateway's own (English) text. */
export function ErrorText({ error, onReload }: { error: unknown; onReload?: () => void }) {
  const t = useTranslations("errors");
  if (!error) return null;
  const code = error instanceof ApiError ? error.code : "";
  const known = code !== "" && t.has(code as "UNAVAILABLE");
  const text = known
    ? t(code as "UNAVAILABLE")
    : error instanceof Error && error.message
      ? error.message
      : t("UNAVAILABLE");
  return (
    <p role="alert" className="my-2 rounded-sm bg-pink px-3 py-2 text-sm text-coral-text">
      {text}{" "}
      {code === "VERSION_CONFLICT" && onReload && (
        <Btn onClick={onReload} className="ml-2">
          {t("reload")}
        </Btn>
      )}
      {code === "STALE_SESSION" && <Link href="/sign-in">{t("signInAgain")}</Link>}
    </p>
  );
}

export function useAction() {
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<unknown>(null);
  async function run<T>(fn: () => Promise<T>): Promise<T | undefined> {
    setBusy(true);
    setError(null);
    try {
      return await fn();
    } catch (e) {
      setError(e);
      return undefined;
    } finally {
      setBusy(false);
    }
  }
  return { busy, error, setError, run };
}

/** Loads on mount and whenever `key` changes; `reload()` loads again. */
export function useLoad<T>(load: () => Promise<T>, key: string) {
  const [state, setState] = useState<{ data: T | null; error: unknown }>({
    data: null,
    error: null,
  });
  const [tick, setTick] = useState(0);
  useEffect(() => {
    let live = true;
    load().then(
      (data) => live && setState({ data, error: null }),
      (error) => live && setState((s) => ({ data: s.data, error })),
    );
    return () => {
      live = false;
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps -- `key` names what `load` reads
  }, [key, tick]);
  return {
    data: state.data,
    error: state.error,
    setData: (data: T) => setState({ data, error: null }),
    reload: () => setTick((n) => n + 1),
  };
}
