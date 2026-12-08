"use client";

import { useEffect, useState } from "react";
import type { ReactNode } from "react";
import { useLocale, useTranslations } from "next-intl";
import { useRouter } from "@/i18n/navigation";
import { signOut } from "@/lib/auth";
import { useIsStaff } from "@/lib/staff";
import { useSession } from "@/lib/session-store";
import { PlaceholderImage } from "@/components/ui/PlaceholderImage";
import { AddressTab } from "./AddressTab";
import { OrdersTab, useOrders } from "./OrdersTab";
import { PrivacyTab } from "./PrivacyTab";
import { ProfileTab } from "./ProfileTab";
import { ErrorText, useProfile } from "./shared";
import { WishlistTab } from "./WishlistTab";

type TabKey = "profile" | "orders" | "address" | "wishlist" | "privacy";

const MENU: { key: TabKey; labelKey: string; iconBg: string; icon: ReactNode }[] = [
  {
    key: "profile",
    labelKey: "menuProfile",
    iconBg: "#FADCD9",
    icon: (
      <svg
        width="18"
        height="18"
        viewBox="0 0 24 24"
        fill="none"
        stroke="#D97B6C"
        strokeWidth="1.7"
        strokeLinecap="round"
        strokeLinejoin="round"
      >
        <path d="M12 12a4 4 0 1 0 0-8 4 4 0 0 0 0 8z" />
        <path d="M4.5 20a7.5 7.5 0 0 1 15 0" />
      </svg>
    ),
  },
  {
    key: "orders",
    labelKey: "menuOrders",
    iconBg: "#FDEBC8",
    icon: (
      <svg
        width="18"
        height="18"
        viewBox="0 0 24 24"
        fill="none"
        stroke="#C89A4B"
        strokeWidth="1.7"
        strokeLinecap="round"
        strokeLinejoin="round"
      >
        <path d="M6 6h15l-1.6 8.5a2 2 0 0 1-2 1.6H9.2a2 2 0 0 1-2-1.6L5.4 4H3" />
        <circle cx="9.5" cy="20" r="1.3" />
        <circle cx="18" cy="20" r="1.3" />
      </svg>
    ),
  },
  {
    key: "address",
    labelKey: "menuAddress",
    iconBg: "#DDEFE8",
    icon: (
      <svg
        width="18"
        height="18"
        viewBox="0 0 24 24"
        fill="none"
        stroke="#5C9E86"
        strokeWidth="1.7"
        strokeLinecap="round"
        strokeLinejoin="round"
      >
        <path d="M12 21s7-5.6 7-11a7 7 0 1 0-14 0c0 5.4 7 11 7 11z" />
        <circle cx="12" cy="10" r="3" />
      </svg>
    ),
  },
  {
    key: "wishlist",
    labelKey: "menuWishlist",
    iconBg: "#EDE4F5",
    icon: (
      <svg
        width="18"
        height="18"
        viewBox="0 0 24 24"
        fill="none"
        stroke="#8B72AE"
        strokeWidth="1.7"
        strokeLinecap="round"
        strokeLinejoin="round"
      >
        <path d="M12 20s-7-4.3-7-9a4 4 0 0 1 7-2.6A4 4 0 0 1 19 11c0 4.7-7 9-7 9z" />
      </svg>
    ),
  },
  {
    key: "privacy",
    labelKey: "menuPrivacy",
    iconBg: "#FDEBC8",
    icon: (
      <svg
        width="18"
        height="18"
        viewBox="0 0 24 24"
        fill="none"
        stroke="#C89A4B"
        strokeWidth="1.7"
        strokeLinecap="round"
        strokeLinejoin="round"
      >
        <path d="M4 8a2 2 0 0 1 2-2h12a2 2 0 0 1 2 2 2 2 0 0 0 0 4 2 2 0 0 1 0 4 2 2 0 0 1-2 2H6a2 2 0 0 1-2-2 2 2 0 0 0 0-4 2 2 0 0 1 0-4z" />
        <path d="M14 8.5v7" />
      </svg>
    ),
  },
];

export function AccountDashboard() {
  const [tab, setTab] = useState<TabKey>("profile");
  const t = useTranslations("AccountDashboard");
  const tp = useTranslations("AccountPage");
  const locale = useLocale();
  const isStaff = useIsStaff();
  const router = useRouter();
  const status = useSession((s) => s.status);
  const { profile, failed, reload } = useProfile();
  const orders = useOrders();
  const [logoutFailed, setLogoutFailed] = useState(false);

  useEffect(() => {
    if (status === "anonymous") router.replace("/login");
  }, [status, router]);

  // Not ok means the session was not revoked and the cookies remain: say so, let them try again.
  async function logout() {
    const r = await signOut();
    setLogoutFailed(!r.ok);
    if (r.ok) router.replace("/");
  }

  return (
    <>
      <section className="container-page">
        <div className="flex flex-wrap items-center gap-7 rounded-2xl bg-[linear-gradient(135deg,var(--color-cream)_0%,var(--color-pink)_100%)] p-[clamp(28px,4vw,56px)] shadow-lg">
          <div className="relative shrink-0">
            <PlaceholderImage label="Ảnh" shape="circle" className="h-[104px] w-[104px]" />
            <span className="absolute -right-0.5 -bottom-0.5 flex h-[34px] w-[34px] items-center justify-center rounded-full bg-white shadow-[0_6px_14px_rgba(196,150,120,.22)]">
              <svg
                width="16"
                height="16"
                viewBox="0 0 24 24"
                fill="none"
                stroke="#E8836F"
                strokeWidth="1.8"
                strokeLinecap="round"
                strokeLinejoin="round"
                aria-hidden="true"
              >
                <path d="M4 8h3l1.5-2h7L17 8h3v11H4z" />
                <circle cx="12" cy="13" r="3.4" />
              </svg>
            </span>
          </div>
          <div className="min-w-[240px] flex-1">
            <p className="mb-1 font-script text-[26px] text-coral">{tp("welcomeBack")}</p>
            <h1 className="text-[clamp(26px,3vw,36px)] font-bold text-ink">{tp("heading")}</h1>
          </div>
          <div className="min-w-[200px] rounded-lg bg-white/80 px-6 py-4 shadow-md">
            <div className="text-[13px] font-bold text-green-dark">{t("pointsTitle")}</div>
            <div className="font-heading text-[34px] leading-none font-bold text-green-dark">
              {orders.points ?? "…"}
            </div>
            <p className="mt-2 text-[12.5px] leading-snug text-green-text">{t("pointsDesc")}</p>
          </div>
        </div>
      </section>

      <section className="container-page pt-7 pb-16">
        <div className="flex flex-wrap items-start gap-7">
          <aside className="w-full max-w-[300px] flex-1 basis-[240px]">
            <nav className="flex flex-col gap-1.5 rounded-lg bg-white p-4 shadow-md">
              {MENU.map((item) => (
                <button
                  key={item.key}
                  type="button"
                  onClick={() => setTab(item.key)}
                  aria-current={tab === item.key ? "page" : undefined}
                  className={`flex w-full items-center gap-3 rounded-[18px] px-4 py-3.5 text-left text-[15px] font-bold transition-colors ${
                    tab === item.key ? "bg-cream text-ink" : "text-label hover:bg-cream"
                  }`}
                >
                  <span
                    className="flex h-[34px] w-[34px] shrink-0 items-center justify-center rounded-full"
                    style={{ background: item.iconBg }}
                  >
                    {item.icon}
                  </span>
                  {t(item.labelKey)}
                </button>
              ))}
              {isStaff && (
                // A plain link: /admin is another app behind the same Envoy, not a storefront route.
                <a
                  href={`/admin/${locale}`}
                  className="flex w-full items-center gap-3 rounded-[18px] px-4 py-3.5 text-left text-[15px] font-bold text-label transition-colors hover:bg-cream"
                >
                  <span
                    className="flex h-[34px] w-[34px] shrink-0 items-center justify-center rounded-full"
                    style={{ background: "#E3E9F7" }}
                  >
                    <svg
                      width="18"
                      height="18"
                      viewBox="0 0 24 24"
                      fill="none"
                      stroke="#5B73B5"
                      strokeWidth="1.7"
                      strokeLinecap="round"
                      strokeLinejoin="round"
                      aria-hidden="true"
                    >
                      <path d="M12 3l8 3v6c0 4.4-3.2 8-8 9-4.8-1-8-4.6-8-9V6l8-3z" />
                      <path d="M9 12l2 2 4-4" />
                    </svg>
                  </span>
                  {t("menuAdmin")}
                </a>
              )}
              <div className="mt-1.5 border-t border-border-4 pt-2.5">
                <button
                  type="button"
                  onClick={logout}
                  className="flex w-full items-center gap-3 rounded-[18px] px-4 py-3.5 text-left text-[15px] font-bold text-coral-dark transition-colors hover:bg-cream"
                >
                  <span className="flex h-[34px] w-[34px] shrink-0 items-center justify-center rounded-full bg-white shadow-[inset_0_0_0_1.5px_var(--color-coral)]">
                    <svg
                      width="16"
                      height="16"
                      viewBox="0 0 24 24"
                      fill="none"
                      stroke="currentColor"
                      strokeWidth="2"
                      strokeLinecap="round"
                      strokeLinejoin="round"
                      aria-hidden="true"
                    >
                      <path d="M9 21H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h4" />
                      <path d="M16 17l5-5-5-5" />
                      <path d="M21 12H9" />
                    </svg>
                  </span>
                  {t("logout")}
                </button>
                {logoutFailed && <ErrorText>{t("logoutFailed")}</ErrorText>}
              </div>
            </nav>
          </aside>

          <div className="min-w-[320px] flex-[999_1_560px]">
            {failed && <ErrorText>{t("errors.UNAVAILABLE")}</ErrorText>}
            {!profile && !failed && (
              <div aria-busy className="h-[320px] animate-pulse rounded-lg bg-white shadow-md" />
            )}
            {profile && tab === "profile" && (
              <ProfileTab profile={profile} reload={reload} openPrivacy={() => setTab("privacy")} />
            )}
            {tab === "orders" && <OrdersTab data={orders} />}
            {profile && tab === "address" && <AddressTab profile={profile} reload={reload} />}
            {tab === "wishlist" && <WishlistTab />}
            {profile && tab === "privacy" && <PrivacyTab profile={profile} reload={reload} />}
          </div>
        </div>
      </section>
    </>
  );
}
