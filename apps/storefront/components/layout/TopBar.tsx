import { getTranslations } from "next-intl/server";

export async function TopBar() {
  const t = await getTranslations("TopBar");

  return (
    <div className="bg-cream-2 px-4 py-2.5 text-center text-sm font-semibold tracking-[.2px] text-label">
      {t("banner")}
    </div>
  );
}
