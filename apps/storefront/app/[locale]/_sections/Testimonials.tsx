import { PlaceholderImage } from "@/components/ui/PlaceholderImage";

const TESTIMONIALS = [
  {
    quote:
      "Mình mua tã và sữa ở đây từ lúc bé mới sinh. Hàng luôn còn hạn dài, đóng gói cẩn thận, giao trong ngày ở Hà Nội. Điều mình thích nhất là được tư vấn kỹ chứ không bị hối mua.",
    name: "Chị Ngọc Anh",
    role: "Mẹ bé Sóc, 8 tháng",
  },
  {
    quote:
      "Đồ chơi gỗ Việt Nam ở Nhà Bé chắc chắn và nhẵn tay, bé chơi cả tháng không hỏng. Giá cũng dễ chịu hơn hàng nhập mà chất lượng không thua kém.",
    name: "Chị Thu Hương",
    role: "Mẹ bé Bơ, 2 tuổi",
  },
  {
    quote:
      "Lần đầu làm mẹ nên mình khá lo. Bảng gợi ý đồ đi sinh theo tuần thai giúp mình chuẩn bị đủ mà không mua thừa. Cảm giác như có người chị đi trước dặn dò.",
    name: "Chị Mai Phương",
    role: "Mẹ bầu 32 tuần",
  },
];

const STAR_PATH = "M12 3.5l2.6 5.3 5.9.9-4.3 4.1 1 5.8-5.2-2.7-5.2 2.7 1-5.8L3.5 9.7l5.9-.9z";

export function Testimonials() {
  return (
    <div className="grid grid-cols-[repeat(auto-fit,minmax(285px,1fr))] gap-6">
      {TESTIMONIALS.map((t) => (
        <div key={t.name} className="rounded-lg bg-white p-7 shadow-md">
          <div className="mb-3.5 flex gap-0.5">
            {Array.from({ length: 5 }).map((_, i) => (
              <svg key={i} width="17" height="17" viewBox="0 0 24 24" fill="var(--color-gold-star)">
                <path d={STAR_PATH} />
              </svg>
            ))}
          </div>
          <p className="mb-[22px] text-[15px] leading-[1.75] text-ink-soft">{t.quote}</p>
          <div className="flex items-center gap-3">
            <PlaceholderImage label="Ảnh" shape="circle" className="h-[52px] w-[52px] shrink-0" />
            <div>
              <div className="text-[15px] font-bold text-ink">{t.name}</div>
              <div className="text-[13px] font-semibold text-muted-2">{t.role}</div>
            </div>
          </div>
        </div>
      ))}
    </div>
  );
}
