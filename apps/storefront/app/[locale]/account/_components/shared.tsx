"use client";

import { useCallback, useEffect, useState, type ReactNode } from "react";
import { GatewayError, type ProfileQuery } from "@nhabe/api-client";
import { ProfileQuery as ProfileDoc } from "@/lib/api/queries";
import { gql } from "@/lib/gql";

export type Profile = NonNullable<ProfileQuery["viewer"]>;

export const inputClass =
  "rounded-md border border-border bg-input-bg px-4 py-3 text-[15px] text-ink outline-none focus:border-coral";

/** A refusal the gateway answered as data: a mutation payload's `userErrors`. */
class UserError extends Error {
  constructor(readonly code: string) {
    super(code);
  }
}

/** The payload, or throws its first user error so `errorCode` reports it like a gateway error. */
export function refused<P extends { userErrors: readonly { code: string }[] }>(payload: P): P {
  if (payload.userErrors.length > 0) throw new UserError(payload.userErrors[0].code);
  return payload;
}

/** The error code of a failed call: the user error's or the gateway's extensions.code, else UNAVAILABLE. */
export function errorCode(e: unknown): string {
  return e instanceof GatewayError || e instanceof UserError ? e.code : "UNAVAILABLE";
}

/** The signed-in shopper's profile, loaded in the browser (SSR never sees the session). */
export function useProfile() {
  const [profile, setProfile] = useState<Profile | null>(null);
  const [failed, setFailed] = useState(false);

  const reload = useCallback(
    () =>
      gql(ProfileDoc, {}).then(
        (data) => {
          setProfile(data.viewer);
          setFailed(false);
        },
        () => setFailed(true),
      ),
    [],
  );

  useEffect(() => {
    reload();
  }, [reload]);

  return { profile, failed, reload };
}

export function Panel({
  title,
  action,
  children,
}: {
  title: string;
  action?: ReactNode;
  children: ReactNode;
}) {
  return (
    <section className="rounded-lg bg-white p-[clamp(20px,2.5vw,30px)] shadow-md">
      <div className="mb-4 flex flex-wrap items-center justify-between gap-4">
        <h2 className="text-[23px] font-bold text-ink">{title}</h2>
        {action}
      </div>
      {children}
    </section>
  );
}

export function Switch({
  on,
  label,
  onChange,
  disabled,
}: {
  on: boolean;
  label: string;
  onChange: (on: boolean) => void;
  disabled?: boolean;
}) {
  return (
    <button
      type="button"
      role="switch"
      aria-checked={on}
      aria-label={label}
      disabled={disabled}
      onClick={() => onChange(!on)}
      className={`flex h-8 w-14 shrink-0 items-center rounded-pill p-1 transition-colors disabled:opacity-50 ${
        on ? "justify-end bg-coral" : "justify-start bg-track"
      }`}
    >
      <span className="h-6 w-6 rounded-full bg-white shadow-sm" />
    </button>
  );
}

export function ErrorText({ children }: { children: ReactNode }) {
  return (
    <p role="alert" className="text-[13.5px] font-semibold text-coral-dark">
      {children}
    </p>
  );
}

/** The error codes the account page has a message for; anything else reads as UNAVAILABLE. */
export const KNOWN_ERRORS = [
  "CONSENT_REQUIRED",
  "LIMIT_REACHED",
  "NOT_FOUND",
  "BAD_USER_INPUT",
  "UNAUTHENTICATED",
  "INVALID_OTP",
  "OTP_EXPIRED",
  "RATE_LIMITED",
  "ROLE_HELD",
  "POLICY_OUTDATED",
];
