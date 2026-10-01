import { getTranslations } from "next-intl/server";
import { Link } from "@/i18n/navigation";
import { SectionHeading } from "@/components/ui/SectionHeading";
import { BlogCard } from "@/components/ui/BlogCard";

const GUIDES = [
  {
    tag: "Ăn dặm",
    title: "Bắt đầu ăn dặm: 7 điều mẹ nên chuẩn bị",
    excerpt: "Thời điểm phù hợp, dấu hiệu bé sẵn sàng và thực đơn tuần đầu tiên cho bé 6 tháng.",
    meta: "5 phút đọc · 12.4k lượt xem",
  },
  {
    tag: "Giấc ngủ",
    title: "Giúp bé ngủ xuyên đêm mà mẹ không kiệt sức",
    excerpt: "Lịch sinh hoạt theo tháng tuổi và cách xây dựng nếp ngủ nhẹ nhàng, không để bé khóc.",
    meta: "7 phút đọc · 9.8k lượt xem",
  },
  {
    tag: "Sức khỏe",
    title: "Chăm da bé mùa hanh khô ở miền Bắc",
    excerpt: "Chọn sản phẩm dưỡng ẩm lành tính và những thành phần mẹ nên tránh cho da bé.",
    meta: "4 phút đọc · 6.1k lượt xem",
  },
];

export async function GuidesPreview() {
  const t = await getTranslations("GuidesPreview");

  return (
    <section id="guides" className="container-page section-pad">
      <div className="mb-8 flex flex-wrap items-end justify-between gap-6">
        <SectionHeading eyebrow={t("eyebrow")} title={t("title")} align="left" />
        <Link href="/article" className="text-[15px] font-bold">
          {t("viewAll")}
        </Link>
      </div>
      <div className="grid grid-cols-[repeat(auto-fit,minmax(285px,1fr))] gap-6">
        {GUIDES.map((g) => (
          <BlogCard key={g.title} href="/article" {...g} />
        ))}
      </div>
    </section>
  );
}
