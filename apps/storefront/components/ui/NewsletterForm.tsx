"use client";

import { useState, type FormEvent } from "react";
import { useTranslations } from "next-intl";

/**
 * `.newsletter-form` from _prototype — the form+toggle itself is identical
 * on the home page and the article page (only the surrounding copy
 * differs), so it's shared rather than duplicated a second time.
 */
export function NewsletterForm() {
  const [subscribed, setSubscribed] = useState(false);
  const t = useTranslations("NewsletterForm");

  function handleSubmit(e: FormEvent<HTMLFormElement>) {
    e.preventDefault();
    setSubscribed(true);
  }

  return (
    <form
      onSubmit={handleSubmit}
      className="flex gap-2.5 rounded-pill bg-white py-2 pr-2 pl-[22px] shadow-[0_10px_26px_rgba(196,150,120,.18)]"
    >
      <input
        type="email"
        required
        placeholder={t("placeholder")}
        disabled={subscribed}
        className="w-full min-w-0 flex-1 border-none bg-transparent text-[15px] text-ink outline-none"
      />
      <button
        type="submit"
        disabled={subscribed}
        className="rounded-pill bg-coral px-7 py-3.5 text-[15px] font-bold whitespace-nowrap text-white transition-transform duration-200 hover:-translate-y-0.5 disabled:hover:translate-y-0"
      >
        {subscribed ? t("subscribed") : t("submit")}
      </button>
    </form>
  );
}
