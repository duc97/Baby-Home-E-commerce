import type { Metadata } from "next";
import { getTranslations } from "next-intl/server";
import { getLocaleAlternates } from "@/i18n/navigation";
import { Breadcrumb } from "@/components/ui/Breadcrumb";
import { Badge } from "@/components/ui/Badge";
import { LinkButton } from "@/components/ui/Button";
import { PlaceholderImage } from "@/components/ui/PlaceholderImage";
import { BlogCard } from "@/components/ui/BlogCard";
import { NewsletterForm } from "@/components/ui/NewsletterForm";
import { ProductMiniCard } from "@/components/product/ProductMiniCard";

export async function generateMetadata(): Promise<Metadata> {
  const t = await getTranslations("ArticlePage");
  return { title: t("pageTitle"), alternates: getLocaleAlternates("/article") };
}

const STEPS = [
  {
    title: "Ghế ăn có đai an toàn.",
    text: "Bé ngồi thẳng lưng giúp giảm nguy cơ hóc và tạo thói quen ăn đúng chỗ.",
  },
  {
    title: "Bộ thìa bát mềm.",
    text: "Chọn silicone hoặc nhựa không BPA, thìa nông lòng vừa miệng bé.",
  },
  {
    title: "Yếm và thảm lót sàn.",
    text: "Bé sẽ bôi bẩn, và điều đó là bình thường. Chuẩn bị trước để mẹ đỡ căng thẳng.",
  },
  {
    title: "Thực đơn tuần đầu đơn giản.",
    text: "Mỗi lần chỉ giới thiệu một nguyên liệu mới, theo dõi 3 ngày để phát hiện dị ứng.",
  },
  {
    title: "Cốc tập uống nước.",
    text: "Từ 6 tháng bé có thể uống vài thìa nước sau bữa ăn.",
  },
  {
    title: "Sổ theo dõi.",
    text: "Ghi lại món đã thử, lượng ăn và phản ứng của bé để trao đổi với bác sĩ khi cần.",
  },
  {
    title: "Sự kiên nhẫn của mẹ.",
    text: "Bé có thể từ chối một món tới 10 lần trước khi chấp nhận. Đừng ép.",
  },
];

const RELATED_PRODUCTS = [
  { name: "Bộ dụng cụ ăn dặm silicone 6 món", ageLabel: "6–12 tháng", price: 389000 },
  { name: "Ghế ăn dặm gấp gọn có đai", ageLabel: "6–12 tháng", price: 1150000 },
  { name: "Yếm ăn silicone có máng hứng", ageLabel: "6–24 tháng", price: 119000 },
  { name: "Cốc tập uống có van chống sặc", ageLabel: "6–18 tháng", price: 165000 },
];

const RELATED_ARTICLES = [
  {
    tag: "Giấc ngủ",
    title: "Giúp bé ngủ xuyên đêm mà mẹ không kiệt sức",
    meta: "7 phút đọc · 9.8k lượt xem",
  },
  {
    tag: "Sức khỏe",
    title: "Chăm da bé mùa hanh khô ở miền Bắc",
    meta: "4 phút đọc · 6.1k lượt xem",
  },
  {
    tag: "Ăn dặm",
    title: "Dấu hiệu dị ứng thức ăn mẹ không nên bỏ qua",
    meta: "6 phút đọc · 7.3k lượt xem",
  },
];

export default async function ArticlePage() {
  const t = await getTranslations("ArticlePage");

  return (
    <>
      <article className="container-narrow pt-7">
        <Breadcrumb
          items={[
            { label: t("breadcrumbHome"), href: "/" },
            { label: t("breadcrumbArticles"), href: "/article" },
            { label: "Ăn dặm" },
          ]}
        />
        <Badge variant="age" size="lg">
          Ăn dặm
        </Badge>
        <h1 className="mt-4 mb-4 text-pretty text-[clamp(30px,4vw,46px)] leading-[1.2] font-bold text-ink">
          Bắt đầu ăn dặm: 7 điều mẹ nên chuẩn bị
        </h1>
        <p className="mb-5.5 text-pretty text-lg leading-[1.75] text-muted">
          Thời điểm phù hợp, dấu hiệu bé đã sẵn sàng và thực đơn tuần đầu tiên cho bé tròn 6 tháng.
        </p>
        <div className="flex flex-wrap items-center gap-3.5 border-b border-border-3 pb-6.5">
          <PlaceholderImage label="Ảnh" shape="circle" className="h-12 w-12 shrink-0" />
          <div>
            <div className="text-[15px] font-bold text-ink">Điều dưỡng Phạm Thu Hà</div>
            <div className="text-[13px] font-semibold text-muted-2">
              Chuyên khoa Nhi · 12 năm kinh nghiệm
            </div>
          </div>
          <span className="ml-auto text-[13px] font-semibold text-muted-3">
            28/08/2026 · 5 phút đọc
          </span>
        </div>
      </article>

      <div className="container-page mt-8 max-w-[1000px]">
        <PlaceholderImage
          label="Ảnh bé ngồi ghế ăn dặm, ánh sáng tự nhiên"
          className="h-[clamp(240px,34vw,420px)] shadow-[0_16px_38px_rgba(196,150,120,.18)]"
        />
      </div>

      <article className="container-narrow pt-10">
        <p className="mb-6.5 text-pretty text-lg leading-[1.85] text-ink-soft">
          Tổ chức Y tế Thế giới khuyến nghị cho bé bú mẹ hoàn toàn trong 6 tháng đầu và bắt đầu ăn
          dặm khi bé tròn 6 tháng. Mốc thời gian này là hướng dẫn chung, còn thời điểm phù hợp nhất
          vẫn phụ thuộc vào từng bé.
        </p>

        <h2 className="mt-4 mb-3 text-pretty text-[clamp(23px,2.6vw,29px)] leading-[1.3] font-bold text-ink">
          Dấu hiệu bé đã sẵn sàng
        </h2>
        <p className="mb-6.5 text-pretty text-lg leading-[1.85] text-ink-soft">
          Trước khi chuẩn bị bát thìa, mẹ hãy quan sát bé trong vài ngày. Bé sẵn sàng ăn dặm thường
          ngồi vững khi có điểm tựa, giữ đầu thẳng, đưa tay với đồ ăn và không còn phản xạ đẩy lưỡi
          khi mẹ chạm thìa vào môi.
        </p>

        <div className="mb-6.5 rounded-lg bg-cream px-7.5 py-7">
          <p className="text-pretty font-script text-2xl leading-[1.5] text-coral-dark">
            Ăn dặm trong năm đầu là để bé làm quen, không phải để thay thế sữa.
          </p>
        </div>

        <h2 className="mt-4 mb-3 text-pretty text-[clamp(23px,2.6vw,29px)] leading-[1.3] font-bold text-ink">
          7 điều mẹ nên chuẩn bị
        </h2>
        <div className="mb-6.5 flex flex-col gap-3.5 rounded-lg bg-white p-7 shadow-md">
          {STEPS.map((step, i) => (
            <div key={step.title} className="flex items-start gap-3.5">
              <span className="mt-0.5 flex h-6.5 w-6.5 shrink-0 items-center justify-center rounded-full bg-green-bg text-[13.5px] font-bold text-green-text">
                {i + 1}
              </span>
              <div className="text-pretty text-base leading-[1.7] text-ink-soft">
                <strong className="text-ink">{step.title}</strong> {step.text}
              </div>
            </div>
          ))}
        </div>

        <h2 className="mt-4 mb-3 text-pretty text-[clamp(23px,2.6vw,29px)] leading-[1.3] font-bold text-ink">
          Thực đơn tuần đầu tiên
        </h2>
        <p className="mb-6.5 text-pretty text-lg leading-[1.85] text-ink-soft">
          Ngày 1 đến ngày 3, mẹ cho bé làm quen với bột gạo loãng pha cùng sữa mẹ hoặc sữa công
          thức, mỗi bữa 1–2 thìa, một lần mỗi ngày vào buổi sáng. Ngày 4 đến ngày 7, mẹ thêm rau củ
          nghiền mịn như bí đỏ, khoai lang hoặc cà rốt, vẫn giữ một bữa mỗi ngày.
        </p>
        <p className="mb-6.5 text-pretty text-lg leading-[1.85] text-ink-soft">
          Sữa vẫn là nguồn dinh dưỡng chính trong suốt năm đầu. Nếu bé ăn ít hơn mẹ mong đợi nhưng
          vẫn tăng cân đều, ngủ tốt và chơi vui, mẹ có thể yên tâm.
        </p>

        <div className="my-9 rounded-[28px] bg-green-bg p-7.5">
          <div className="mb-2.5 font-heading text-xl font-bold text-green-dark">Mẹ cần lưu ý</div>
          <p className="text-pretty text-base leading-[1.8] text-green-text">
            Bài viết mang tính tham khảo. Nếu bé sinh non, nhẹ cân hoặc có tiền sử dị ứng, mẹ nên
            hỏi ý kiến bác sĩ nhi trước khi bắt đầu ăn dặm.
          </p>
        </div>

        <div className="flex flex-wrap items-center gap-4.5 rounded-lg bg-white p-6.5 shadow-md">
          <PlaceholderImage label="Ảnh" shape="circle" className="h-[72px] w-[72px] shrink-0" />
          <div className="min-w-[260px] flex-1">
            <div className="text-base font-bold text-ink">Điều dưỡng Phạm Thu Hà</div>
            <p className="mt-1.5 text-pretty text-[14.5px] leading-[1.7] text-muted">
              Cố vấn dinh dưỡng của Nhà Bé, đồng hành cùng hơn 4.000 gia đình trong giai đoạn ăn dặm
              và tập ngủ.
            </p>
          </div>
          <LinkButton href="/catalog" variant="soft">
            {t("askQuestion")}
          </LinkButton>
        </div>
      </article>

      <section className="container-page section-pad">
        <h2 className="font-heading text-[clamp(26px,3vw,38px)] font-bold text-ink">
          {t("relatedProductsTitle")}
        </h2>
        <p className="mt-2 mb-6 text-[15.5px] font-semibold text-muted-2">
          {t("relatedProductsSubtitle")}
        </p>
        <div className="grid grid-cols-[repeat(auto-fill,minmax(250px,1fr))] gap-6">
          {RELATED_PRODUCTS.map((p) => (
            <ProductMiniCard key={p.name} {...p} />
          ))}
        </div>
      </section>

      <section className="container-page section-pad">
        <h2 className="mb-6 font-heading text-[clamp(26px,3vw,38px)] font-bold text-ink">
          {t("relatedArticlesTitle")}
        </h2>
        <div className="grid grid-cols-[repeat(auto-fit,minmax(285px,1fr))] gap-6">
          {RELATED_ARTICLES.map((a) => (
            <BlogCard key={a.title} href="/article" {...a} />
          ))}
        </div>
      </section>

      <section className="container-page mt-[72px]">
        <div className="grid grid-cols-[repeat(auto-fit,minmax(300px,1fr))] items-center gap-8 rounded-2xl bg-[linear-gradient(135deg,var(--color-pink)_0%,var(--color-cream-2)_100%)] p-[clamp(28px,4vw,52px)] shadow-lg">
          <div>
            <p className="mb-1.5 font-script text-[28px] text-coral-dark">
              {t("newsletterScript")}
            </p>
            <h2 className="mb-3 text-[clamp(26px,3vw,34px)] font-bold text-ink">
              {t("newsletterTitle")}
            </h2>
            <p className="max-w-[440px] text-pretty text-base leading-[1.7] text-label">
              {t("newsletterBody")}
            </p>
          </div>
          <NewsletterForm />
        </div>
      </section>
    </>
  );
}
