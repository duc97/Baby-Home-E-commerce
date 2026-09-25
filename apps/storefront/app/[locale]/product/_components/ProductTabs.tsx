"use client";

import { useState } from "react";
import { useTranslations } from "next-intl";
import { PillButton } from "@/components/ui/PillButton";
import { PlaceholderImage } from "@/components/ui/PlaceholderImage";

/** Tab `label`s are fixed UI chrome (translated below); `title`/`paragraphs`
 * are the product's own content — real product data in Giai đoạn 3, not UI
 * copy, so left untranslated like the rest of this single mock product. */
const TABS = {
  mota: {
    labelKey: "tabDescription",
    title: "Dinh dưỡng cho 6 tháng đầu đời",
    paragraphs: [
      "Sữa công thức số 1 hữu cơ được sản xuất từ nguồn sữa bò hữu cơ đạt chuẩn Organic châu Âu, dành cho bé từ 0 đến 6 tháng tuổi khi mẹ không đủ sữa hoặc cần bổ sung.",
      "Công thức bổ sung HMO, DHA và ARA theo tỉ lệ khuyến nghị của Viện Dinh dưỡng Quốc gia, hỗ trợ phát triển não bộ và thị giác trong giai đoạn vàng đầu đời.",
      "Đạm whey thủy phân một phần giúp bé dễ tiêu hóa, giảm tình trạng đầy hơi và táo bón thường gặp khi chuyển sang sữa công thức.",
    ],
  },
  thanhphan: {
    labelKey: "tabIngredients",
    title: "Bảng thành phần công khai",
    paragraphs: [
      "Sữa bò hữu cơ (72%), lactose hữu cơ, dầu thực vật hữu cơ (hướng dương, hạt cải, dừa), whey protein cô đặc, HMO 2’-FL, DHA từ tảo biển, ARA.",
      "Vitamin và khoáng chất: A, D3, E, K1, B1, B2, B6, B12, C, canxi, sắt, kẽm, i-ốt, selen, axit folic.",
      "Không chứa đường mía bổ sung, không hương liệu tổng hợp, không chất bảo quản, không dầu cọ.",
    ],
  },
  huongdan: {
    labelKey: "tabGuide",
    title: "Pha đúng cách cho bé",
    paragraphs: [
      "Rửa tay sạch và tiệt trùng bình sữa trước khi pha. Đun sôi nước rồi để nguội đến khoảng 40–50°C.",
      "Đong nước theo bảng hướng dẫn trên hộp, thêm số thìa bột gạt ngang tương ứng, lắc nhẹ theo chiều tròn đến khi tan hoàn toàn.",
      "Cho bé dùng trong vòng 2 giờ sau khi pha. Đậy kín nắp, bảo quản nơi khô ráo và dùng hết trong 30 ngày kể từ khi mở hộp.",
    ],
  },
} as const;

type TabKey = keyof typeof TABS | "danhgia";

const REVIEWS = [
  {
    name: "Chị Ngọc Anh",
    role: "Mẹ bé Sóc, 4 tháng",
    quote:
      "Bé nhà mình hợp sữa này, không bị táo. Pha tan nhanh, không vón cục. Mua ở Nhà Bé được kiểm tra date trước khi giao nên rất yên tâm.",
  },
  {
    name: "Chị Hải Yến",
    role: "Mẹ bé Nghé, 2 tháng",
    quote:
      "Mình so giá vài nơi thì đây rẻ hơn khoảng 60k mà vẫn có tem chống giả. Hộp giao tới nguyên seal, gói chống sốc kỹ.",
  },
  {
    name: "Chị Thanh Trúc",
    role: "Mẹ bé Xoài, 5 tháng",
    quote:
      "Được điều dưỡng tư vấn liều lượng theo cân nặng của bé trước khi mua, mình thấy rất chu đáo. Sẽ mua lại combo 2 hộp.",
  },
];

export function ProductTabs() {
  const [tab, setTab] = useState<TabKey>("mota");
  const t = useTranslations("ProductTabs");

  return (
    <>
      <div className="mb-5.5 flex flex-wrap gap-2">
        {Object.entries(TABS).map(([key, tabInfo]) => (
          <PillButton key={key} active={tab === key} onClick={() => setTab(key as TabKey)}>
            {t(tabInfo.labelKey)}
          </PillButton>
        ))}
        <PillButton active={tab === "danhgia"} onClick={() => setTab("danhgia")}>
          {t("tabReviews", { count: 312 })}
        </PillButton>
      </div>

      <div className="rounded-lg bg-white p-[clamp(24px,3vw,40px)] shadow-md">
        {tab === "danhgia" ? (
          <div className="grid grid-cols-[repeat(auto-fit,minmax(280px,1fr))] gap-6">
            {REVIEWS.map((r) => (
              <div key={r.name} className="rounded-[22px] bg-cream p-6">
                <div className="mb-3.5 flex items-center gap-3">
                  <PlaceholderImage
                    label="Ảnh"
                    shape="circle"
                    className="h-[46px] w-[46px] shrink-0"
                  />
                  <div>
                    <div className="text-[14.5px] font-bold text-ink">{r.name}</div>
                    <div className="text-[12.5px] font-semibold text-muted-2">{r.role}</div>
                  </div>
                </div>
                <p className="text-pretty text-[14.5px] leading-[1.7] text-ink-soft">{r.quote}</p>
              </div>
            ))}
          </div>
        ) : (
          <div>
            <h3 className="mb-3.5 font-heading text-2xl font-bold text-ink">{TABS[tab].title}</h3>
            {TABS[tab].paragraphs.map((p) => (
              <p
                key={p}
                className="mb-3.5 max-w-[820px] text-pretty text-base leading-[1.8] text-ink-soft"
              >
                {p}
              </p>
            ))}
          </div>
        )}
      </div>
    </>
  );
}
