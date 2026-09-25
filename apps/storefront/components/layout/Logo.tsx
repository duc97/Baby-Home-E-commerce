import { getTranslations } from "next-intl/server";
import { Link } from "@/i18n/navigation";

/**
 * Reused in both Header and Footer (with the tagline hidden in the smaller
 * "sm" size) — the one piece of layout duplication the prototype had that's
 * worth a dedicated component per components/README.md's "reused in 2+
 * places" rule.
 */
export async function Logo({ size = "md" }: { size?: "md" | "sm" }) {
  const isSmall = size === "sm";
  const t = await getTranslations("Brand");

  return (
    <Link href="/" className="flex items-center gap-2.5">
      <span
        className={`flex shrink-0 items-center justify-center rounded-full bg-pink ${
          isSmall ? "h-10 w-10" : "h-11 w-11"
        }`}
      >
        <svg
          width={isSmall ? 23 : 26}
          height={isSmall ? 23 : 26}
          viewBox="0 0 24 24"
          fill="none"
          stroke="var(--color-coral)"
          strokeWidth="1.6"
          strokeLinecap="round"
          strokeLinejoin="round"
        >
          <path d="M12 20s-7-4.3-7-9a4 4 0 0 1 7-2.6A4 4 0 0 1 19 11c0 4.7-7 9-7 9z" />
        </svg>
      </span>
      {isSmall ? (
        <span className="font-heading text-[23px] font-bold text-ink">{t("name")}</span>
      ) : (
        <span className="flex flex-col leading-none">
          <span className="font-heading text-2xl font-bold text-ink">{t("name")}</span>
          <span className="mt-0.5 text-[11px] font-semibold tracking-[2px] text-muted-3">
            {t("tagline")}
          </span>
        </span>
      )}
    </Link>
  );
}
