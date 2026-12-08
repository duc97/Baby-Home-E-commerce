import { TERMS_VERSION } from "@/lib/auth";

// Placeholder text written by the dev team, not reviewed by a lawyer. Replace it before launch, and
// bump TERMS_VERSION (lib/auth.ts) together with any change: sign-in sends the version shown here.
export interface TermsSection {
  heading: string;
  paragraphs: string[];
}

export interface TermsDocument {
  title: string;
  draftNotice: string;
  sections: TermsSection[];
}

const vi: TermsDocument = {
  title: `Điều khoản sử dụng và Chính sách bảo mật (phiên bản ${TERMS_VERSION})`,
  draftNotice: "Bản tạm thời, đang chờ nội dung chính thức đã được tư vấn pháp lý.",
  sections: [
    {
      heading: "1. Tài khoản",
      paragraphs: [
        "Mẹ đăng nhập bằng số điện thoại và mã OTP gửi tới số đó. Mỗi số điện thoại là một tài khoản.",
        "Mẹ chịu trách nhiệm giữ an toàn cho điện thoại nhận mã. Nhà Bé không bao giờ hỏi mã OTP qua điện thoại hay tin nhắn.",
      ],
    },
    {
      heading: "2. Đặt hàng và giá",
      paragraphs: [
        "Giá hiển thị trên trang có thể thay đổi. Giá áp dụng là giá tại thời điểm đơn được xác nhận; nếu giá đổi trong lúc mẹ đặt, hệ thống sẽ báo để mẹ xem lại.",
        "Đơn chỉ được giữ hàng trong thời gian thanh toán. Hết thời gian, đơn tự huỷ và hàng được trả về kho.",
      ],
    },
    {
      heading: "3. Đổi trả",
      paragraphs: [
        "Sản phẩm còn nguyên tem, chưa sử dụng được đổi trả trong 30 ngày kể từ khi nhận hàng. Sữa công thức và sản phẩm đã mở nắp không áp dụng đổi trả, trừ khi lỗi từ nhà sản xuất.",
      ],
    },
    {
      heading: "4. Dữ liệu cá nhân",
      paragraphs: [
        "Nhà Bé lưu số điện thoại, địa chỉ giao hàng và lịch sử đơn để giao hàng và chăm sóc khách hàng, theo Nghị định 13/2023/NĐ-CP.",
        "Thông tin về bé, gợi ý cá nhân hoá và tin khuyến mãi chỉ dùng khi mẹ đồng ý riêng trong trang tài khoản, và mẹ có thể rút lại bất cứ lúc nào.",
        "Mẹ có thể tải toàn bộ dữ liệu của mình hoặc xoá tài khoản trong trang tài khoản.",
      ],
    },
    {
      heading: "5. Liên hệ",
      paragraphs: [
        "Mọi thắc mắc về điều khoản hoặc dữ liệu cá nhân, mẹ liên hệ hotline 1900 0000.",
      ],
    },
  ],
};

const en: TermsDocument = {
  title: `Terms of Use and Privacy Policy (version ${TERMS_VERSION})`,
  draftNotice: "Temporary text, pending the official legally reviewed version.",
  sections: [
    {
      heading: "1. Your account",
      paragraphs: [
        "You sign in with your phone number and a one-time code sent to it. Each phone number is one account.",
        "Keep the phone that receives the codes safe. Nhà Bé never asks for a code by call or message.",
      ],
    },
    {
      heading: "2. Orders and prices",
      paragraphs: [
        "Prices on the site may change. The price that applies is the one when the order is confirmed; if it changes while you check out, we tell you so you can review it.",
        "Stock is held only while you pay. When that time runs out the order is cancelled and the stock released.",
      ],
    },
    {
      heading: "3. Returns",
      paragraphs: [
        "Unused items with their seals intact can be returned within 30 days of delivery. Infant formula and opened products cannot be returned unless faulty.",
      ],
    },
    {
      heading: "4. Personal data",
      paragraphs: [
        "We keep your phone number, delivery addresses and order history to deliver and support your orders, under Vietnam's Decree 13/2023/ND-CP.",
        "Your child's details, personalised recommendations and promotional messages are used only with your separate consent in your account, which you can withdraw at any time.",
        "You can download all your data or delete your account from your account page.",
      ],
    },
    {
      heading: "5. Contact",
      paragraphs: ["For questions about these terms or your data, call 1900 0000."],
    },
  ],
};

export const TERMS: Record<string, TermsDocument> = { vi, en };
