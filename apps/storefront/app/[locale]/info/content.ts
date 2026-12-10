/**
 * The footer's support and "about" pages. Sample wording grounded in what the shop does today
 * (free shipping from 399.000₫, 30-day returns, hotline, OTP sign-in, loyalty points): the owner
 * confirms it before launch, which the notice on every page says. Like the terms page, this is
 * content, not interface copy, so it lives here and not in messages/.
 */
export interface Section {
  heading: string;
  paragraphs?: string[];
  items?: string[];
}

export interface InfoDoc {
  title: string;
  intro: string;
  sections: Section[];
}

export const INFO_SLUGS = [
  "order-guide",
  "returns",
  "shipping-payment",
  "faq",
  "nurse-advice",
  "our-story",
  "quality",
  "stores",
  "careers",
  "partnership",
] as const;
export type InfoSlug = (typeof INFO_SLUGS)[number];

export const isInfoSlug = (s: string): s is InfoSlug =>
  (INFO_SLUGS as readonly string[]).includes(s);

export const DRAFT_NOTICE: Record<string, string> = {
  vi: "Nội dung mẫu, đang chờ Nhà Bé xác nhận trước khi ra mắt chính thức.",
  en: "Sample wording, waiting for Nhà Bé to confirm it before launch.",
};

export const INFO: Record<InfoSlug, Record<"vi" | "en", InfoDoc>> = {
  "order-guide": {
    vi: {
      title: "Hướng dẫn đặt hàng",
      intro: "Đặt hàng ở Nhà Bé chỉ mất vài phút. Mẹ làm theo các bước sau nhé.",
      sections: [
        {
          heading: "Các bước đặt hàng",
          items: [
            "Chọn sản phẩm: duyệt theo nhóm hàng hoặc theo độ tuổi của bé, hoặc gõ tên vào ô tìm kiếm.",
            "Bấm dấu + trên thẻ sản phẩm, hoặc “Thêm vào giỏ” ở trang chi tiết (chọn đúng phân loại, ví dụ hộp 400g hay 800g).",
            "Mở giỏ hàng, kiểm tra số lượng và giá, rồi bấm thanh toán.",
            "Đăng nhập bằng số điện thoại: Nhà Bé gửi mã xác nhận 6 số qua tin nhắn, mẹ không cần nhớ mật khẩu.",
            "Chọn địa chỉ giao hàng, phương thức thanh toán, nhập mã giảm giá hoặc điểm thưởng nếu có.",
            "Xác nhận đơn. Nhà Bé gửi thông báo khi đơn được xác nhận, và mẹ theo dõi trong mục Tài khoản.",
          ],
        },
        {
          heading: "Lưu ý",
          items: [
            "Giỏ hàng của mẹ được giữ lại khi đăng nhập, kể cả giỏ mẹ chọn lúc chưa đăng nhập.",
            "Giá và tồn kho được kiểm tra lại khi thanh toán: nếu có thay đổi, Nhà Bé báo cho mẹ trước khi đặt.",
            "Mã giảm giá, điểm thưởng và flash sale không áp dụng cho sữa công thức dành cho bé dưới 24 tháng.",
          ],
        },
        {
          heading: "Cần giúp đỡ?",
          paragraphs: ["Gọi hotline 1900 6868 (8:00 – 21:00 mỗi ngày), Nhà Bé đặt hộ mẹ."],
        },
      ],
    },
    en: {
      title: "How to order",
      intro: "Ordering at Nhà Bé takes a few minutes. Follow these steps.",
      sections: [
        {
          heading: "Steps",
          items: [
            "Pick products: browse by group or by your baby's age, or search by name.",
            "Tap + on a product card, or “Add to cart” on the product page (choose the right variant, e.g. 400g or 800g).",
            "Open the cart, check quantities and prices, then check out.",
            "Sign in with your phone number: Nhà Bé texts you a 6-digit code, so there is no password to remember.",
            "Choose the delivery address and payment method, and enter a voucher or loyalty points if you have any.",
            "Confirm. Nhà Bé notifies you when the order is confirmed, and you can follow it under Account.",
          ],
        },
        {
          heading: "Good to know",
          items: [
            "Your cart is kept when you sign in, including the one you filled before signing in.",
            "Prices and stock are checked again at checkout: if something changed, you are told before you order.",
            "Vouchers, points and flash sales do not apply to infant formula for babies under 24 months.",
          ],
        },
        {
          heading: "Need help?",
          paragraphs: [
            "Call 1900 6868 (8:00 – 21:00 every day) and we will place the order for you.",
          ],
        },
      ],
    },
  },
  returns: {
    vi: {
      title: "Chính sách đổi trả",
      intro: "Nhà Bé nhận đổi trả trong 30 ngày kể từ ngày mẹ nhận hàng.",
      sections: [
        {
          heading: "Được đổi trả khi",
          items: [
            "Sản phẩm bị lỗi do nhà sản xuất hoặc hư hỏng trong lúc vận chuyển.",
            "Giao sai sản phẩm, sai phân loại hoặc thiếu hàng so với đơn.",
            "Sản phẩm còn nguyên tem, nhãn, bao bì và chưa qua sử dụng (đối với đổi vì lý do cá nhân).",
          ],
        },
        {
          heading: "Không áp dụng đổi trả với",
          items: [
            "Sữa, thực phẩm và sản phẩm dùng cho miệng bé đã mở nắp hoặc đã sử dụng, trừ khi sản phẩm bị lỗi.",
            "Đồ lót, đồ dùng vệ sinh cá nhân đã mở, vì lý do an toàn cho bé.",
            "Sản phẩm quá 30 ngày kể từ ngày nhận.",
          ],
        },
        {
          heading: "Cách đổi trả",
          items: [
            "Liên hệ hotline 1900 6868 hoặc nhắn điều dưỡng của Nhà Bé, nêu mã đơn và lý do.",
            "Chụp ảnh sản phẩm và bao bì để Nhà Bé xác nhận nhanh hơn.",
            "Nhà Bé hướng dẫn gửi lại hàng hoặc cho nhân viên đến nhận, rồi đổi sản phẩm mới hoặc hoàn tiền.",
          ],
        },
        {
          heading: "Hoàn tiền",
          paragraphs: [
            "Tiền được hoàn về đúng phương thức mẹ đã thanh toán. Với đơn thanh toán khi nhận hàng, Nhà Bé sẽ hỏi mẹ tài khoản nhận hoàn tiền. Mã giảm giá và điểm thưởng đã dùng cho đơn được trả lại cho mẹ khi đơn bị hủy.",
          ],
        },
      ],
    },
    en: {
      title: "Return policy",
      intro: "Nhà Bé accepts returns and exchanges within 30 days of delivery.",
      sections: [
        {
          heading: "You can return when",
          items: [
            "The product is defective or was damaged in transit.",
            "The wrong product or variant was sent, or something is missing from the order.",
            "The product still has its tags, labels and packaging and is unused (for a change of mind).",
          ],
        },
        {
          heading: "We cannot take back",
          items: [
            "Formula, food and anything a baby puts in their mouth once opened or used, unless it is defective.",
            "Underwear and opened personal-care items, for your baby's safety.",
            "Products more than 30 days after delivery.",
          ],
        },
        {
          heading: "How to return",
          items: [
            "Call 1900 6868 or message a Nhà Bé nurse with the order number and the reason.",
            "Send photos of the product and its packaging so we can confirm faster.",
            "We explain how to send it back or arrange a pickup, then exchange it or refund you.",
          ],
        },
        {
          heading: "Refunds",
          paragraphs: [
            "Money goes back by the method you paid with. For cash on delivery we ask where to send the refund. Vouchers and points used on an order are given back when it is cancelled.",
          ],
        },
      ],
    },
  },
  "shipping-payment": {
    vi: {
      title: "Vận chuyển & thanh toán",
      intro: "Nhà Bé giao hàng toàn quốc, miễn phí cho đơn từ 399.000₫.",
      sections: [
        {
          heading: "Vận chuyển",
          items: [
            "Miễn phí giao hàng cho đơn từ 399.000₫. Đơn nhỏ hơn có phí giao hàng, hiển thị rõ ở bước thanh toán trước khi mẹ xác nhận.",
            "Thời gian giao thường là 1–2 ngày ở nội thành và 3–5 ngày ở các tỉnh; có thể lâu hơn vào dịp lễ, Tết.",
            "Mẹ nhận thông báo khi đơn được xác nhận và khi đơn bị hủy, và xem trạng thái đơn trong mục Tài khoản.",
            "Hàng được kiểm tra trước khi đóng gói, mẹ nên kiểm tra lại khi nhận.",
          ],
        },
        {
          heading: "Thanh toán",
          items: [
            "Thanh toán khi nhận hàng (COD).",
            "Thanh toán trực tuyến qua cổng thanh toán: đơn được giữ 15 phút để mẹ hoàn tất, quá hạn đơn tự hủy và hàng được trả về kho.",
            "Mã giảm giá và điểm thưởng (1 điểm = 10₫) được trừ ngay ở bước thanh toán; tổng giảm từ mã và điểm tối đa 50% mỗi sản phẩm.",
          ],
        },
        {
          heading: "Bảo mật",
          paragraphs: [
            "Nhà Bé không lưu số thẻ của mẹ. Thông tin cá nhân chỉ dùng để giao hàng và hỗ trợ.",
          ],
        },
      ],
    },
    en: {
      title: "Shipping & payment",
      intro: "Nhà Bé delivers nationwide, free for orders from 399.000₫.",
      sections: [
        {
          heading: "Shipping",
          items: [
            "Free delivery for orders from 399.000₫. Smaller orders carry a delivery fee, shown clearly at checkout before you confirm.",
            "Delivery usually takes 1–2 days in the cities and 3–5 days elsewhere; longer around public holidays and Tết.",
            "You are notified when an order is confirmed or cancelled, and can follow its status under Account.",
            "Goods are checked before packing; please check them again on arrival.",
          ],
        },
        {
          heading: "Payment",
          items: [
            "Cash on delivery (COD).",
            "Online payment through the payment gateway: an order is held for 15 minutes for you to finish, then it is cancelled and the goods go back to stock.",
            "Vouchers and points (1 point = 10₫) are deducted at checkout; vouchers and points together take off at most 50% of a product.",
          ],
        },
        {
          heading: "Privacy",
          paragraphs: [
            "Nhà Bé does not store your card number. Personal details are used only for delivery and support.",
          ],
        },
      ],
    },
  },
  faq: {
    vi: {
      title: "Câu hỏi thường gặp",
      intro: "Những điều các mẹ hay hỏi nhất. Chưa thấy câu trả lời? Gọi 1900 6868.",
      sections: [
        {
          heading: "Tôi có cần tạo tài khoản bằng mật khẩu không?",
          paragraphs: [
            "Không. Mẹ đăng nhập bằng số điện thoại và mã xác nhận 6 số gửi qua tin nhắn.",
          ],
        },
        {
          heading: "Sao sữa công thức không áp dụng được mã giảm giá?",
          paragraphs: [
            "Theo quy định, sữa công thức cho bé dưới 24 tháng không được khuyến mại. Vì vậy mã giảm giá, điểm thưởng và flash sale không áp dụng cho nhóm này.",
          ],
        },
        {
          heading: "Điểm thưởng dùng thế nào?",
          paragraphs: [
            "1 điểm bằng 10₫. Mẹ nhập số điểm muốn dùng ở bước thanh toán. Điểm có hạn sử dụng, điểm sắp hết hạn được dùng trước.",
          ],
        },
        {
          heading: "Giá ở giỏ hàng khác giá lúc tôi thêm vào?",
          paragraphs: [
            "Giá có thể đổi (khuyến mại kết thúc, điều chỉnh giá). Nhà Bé luôn kiểm tra lại khi thanh toán và báo cho mẹ trước khi đặt.",
          ],
        },
        {
          heading: "Tôi muốn hủy đơn thì sao?",
          paragraphs: [
            "Mẹ gọi hotline sớm nhất có thể. Đơn chưa giao được hủy, hàng và ưu đãi đã dùng được trả lại.",
          ],
        },
        {
          heading: "Làm sao xóa tài khoản và dữ liệu của tôi?",
          paragraphs: [
            "Mẹ có thể xuất dữ liệu và xóa tài khoản trong mục Tài khoản. Khi xóa, thông tin cá nhân được xóa khỏi hệ thống.",
          ],
        },
      ],
    },
    en: {
      title: "Frequently asked questions",
      intro: "What mothers ask most. Not here? Call 1900 6868.",
      sections: [
        {
          heading: "Do I need a password?",
          paragraphs: [
            "No. You sign in with your phone number and a 6-digit code sent by text message.",
          ],
        },
        {
          heading: "Why can't I use a voucher on formula?",
          paragraphs: [
            "By regulation, formula for babies under 24 months cannot be promoted, so vouchers, points and flash sales do not apply to it.",
          ],
        },
        {
          heading: "How do loyalty points work?",
          paragraphs: [
            "1 point is worth 10₫. Enter the points you want to use at checkout. Points expire, and the ones expiring first are spent first.",
          ],
        },
        {
          heading: "The price in my cart differs from when I added it?",
          paragraphs: [
            "Prices can change (a promotion ends, a price is adjusted). We always check again at checkout and tell you before you order.",
          ],
        },
        {
          heading: "How do I cancel an order?",
          paragraphs: [
            "Call the hotline as soon as you can. An order not yet shipped can be cancelled, and goods and offers used are given back.",
          ],
        },
        {
          heading: "How do I delete my account and data?",
          paragraphs: [
            "You can export your data and delete your account under Account. When you delete it, your personal details are erased.",
          ],
        },
      ],
    },
  },
  "nurse-advice": {
    vi: {
      title: "Tư vấn cùng điều dưỡng",
      intro: "Điều dưỡng nhi của Nhà Bé giúp mẹ chọn sản phẩm theo tháng tuổi và cân nặng của bé.",
      sections: [
        {
          heading: "Nhà Bé có thể giúp mẹ",
          items: [
            "Chọn sữa, tã, đồ dùng phù hợp với độ tuổi và nhu cầu của bé.",
            "Giải đáp cách dùng sản phẩm và những điều cần lưu ý khi chọn mua.",
            "Hướng dẫn đặt hàng, đổi trả và theo dõi đơn.",
          ],
        },
        {
          heading: "Cách liên hệ",
          items: ["Hotline: 1900 6868", "Giờ hỗ trợ: 8:00 – 21:00 mỗi ngày"],
        },
        {
          heading: "Lưu ý",
          paragraphs: [
            "Tư vấn của Nhà Bé là gợi ý chọn sản phẩm, không thay thế chẩn đoán hay chỉ định của bác sĩ. Khi bé có dấu hiệu bất thường về sức khỏe, mẹ hãy đưa bé đến cơ sở y tế.",
          ],
        },
      ],
    },
    en: {
      title: "Talk to a nurse",
      intro: "Nhà Bé's pediatric nurses help you choose products by your baby's age and weight.",
      sections: [
        {
          heading: "We can help you",
          items: [
            "Pick formula, diapers and gear that suit your baby's age and needs.",
            "Explain how to use a product and what to look for when buying.",
            "Walk you through ordering, returns and tracking an order.",
          ],
        },
        {
          heading: "How to reach us",
          items: ["Hotline: 1900 6868", "Hours: 8:00 – 21:00 every day"],
        },
        {
          heading: "Please note",
          paragraphs: [
            "Our advice helps you choose products; it does not replace a doctor's diagnosis or instructions. If your baby shows signs of ill health, please see a medical facility.",
          ],
        },
      ],
    },
  },
  "our-story": {
    vi: {
      title: "Câu chuyện của chúng tôi",
      intro:
        "Nhà Bé bắt đầu từ một mong muốn giản dị: chọn đồ cho con người khác như đang chọn cho con mình.",
      sections: [
        {
          heading: "Vì sao có Nhà Bé",
          paragraphs: [
            "Làm mẹ lần đầu, ai cũng từng đứng trước hàng trăm sản phẩm mà không biết cái nào hợp với con. Nhà Bé ra đời để việc đó nhẹ nhàng hơn: sản phẩm rõ nguồn gốc, thông tin dễ hiểu, giá minh bạch.",
          ],
        },
        {
          heading: "Chúng tôi làm gì",
          paragraphs: [
            "Nhà Bé là cửa hàng trực tuyến cho mẹ bầu và bé từ sơ sinh đến 6 tuổi: sữa và dinh dưỡng, tã và vệ sinh, đồ chơi phát triển, quần áo, đồ cho mẹ bầu và sau sinh.",
          ],
        },
        {
          heading: "Điều chúng tôi giữ",
          items: [
            "Chọn từng sản phẩm, ưu tiên hàng lành tính và hàng Việt chất lượng cao.",
            "Giá và thông tin minh bạch, kiểm tra lại khi mẹ thanh toán.",
            "Đổi trả trong 30 ngày, hỗ trợ mỗi ngày từ 8:00 đến 21:00.",
          ],
        },
      ],
    },
    en: {
      title: "Our story",
      intro:
        "Nhà Bé began with a simple wish: to choose for other people's children the way we choose for our own.",
      sections: [
        {
          heading: "Why Nhà Bé",
          paragraphs: [
            "Every first-time mother has stood in front of hundreds of products with no idea which suits her child. Nhà Bé exists to make that easier: clear origins, plain information, honest prices.",
          ],
        },
        {
          heading: "What we do",
          paragraphs: [
            "Nhà Bé is an online store for expecting mothers and children from newborn to 6 years: formula and nutrition, diapers and hygiene, developmental toys, clothes, and maternity and postnatal care.",
          ],
        },
        {
          heading: "What we hold to",
          items: [
            "We pick each product, favouring gentle goods and high-quality Vietnamese products.",
            "Prices and information are transparent, and checked again when you pay.",
            "30-day returns and support every day from 8:00 to 21:00.",
          ],
        },
      ],
    },
  },
  quality: {
    vi: {
      title: "Tiêu chuẩn chọn hàng",
      intro: "Mỗi sản phẩm lên kệ ở Nhà Bé đều phải qua những bước kiểm tra sau.",
      sections: [
        {
          heading: "Tiêu chí",
          items: [
            "Nguồn gốc rõ ràng: nhà sản xuất hoặc nhà phân phối chính thức, có giấy tờ công bố sản phẩm.",
            "Thành phần lành tính, phù hợp độ tuổi ghi trên bao bì; sản phẩm được gắn khoảng tháng tuổi phù hợp để mẹ dễ lọc.",
            "Đánh dấu rõ sản phẩm hữu cơ, không BPA, và hàng Việt Nam chất lượng cao để mẹ dễ chọn.",
            "Hạn sử dụng còn dài khi giao; hàng được bảo quản đúng điều kiện.",
          ],
        },
        {
          heading: "Sau khi bán",
          items: [
            "Chỉ đánh giá từ mẹ đã mua hàng mới được hiển thị, và được kiểm duyệt trước khi đăng.",
            "Sản phẩm có vấn đề được ngừng bán ngay và thông báo cho các mẹ đã mua.",
          ],
        },
      ],
    },
    en: {
      title: "How we choose",
      intro: "Every product on Nhà Bé's shelves goes through these checks.",
      sections: [
        {
          heading: "Criteria",
          items: [
            "Clear origin: the manufacturer or an official distributor, with product registration papers.",
            "Gentle ingredients that suit the age on the pack; each product carries its age range so you can filter easily.",
            "Organic, BPA-free and high-quality Vietnamese goods are clearly marked.",
            "Long shelf life on delivery; goods are stored correctly.",
          ],
        },
        {
          heading: "After the sale",
          items: [
            "Only reviews from mothers who bought the product are shown, and they are moderated before they are posted.",
            "A product with a problem is pulled from sale at once, and buyers are told.",
          ],
        },
      ],
    },
  },
  stores: {
    vi: {
      title: "Hệ thống cửa hàng",
      intro: "Hiện Nhà Bé bán hàng trực tuyến và giao toàn quốc, chưa có cửa hàng trực tiếp.",
      sections: [
        {
          heading: "Mẹ mua hàng thế nào",
          items: [
            "Đặt hàng trên website và nhận hàng tại nhà.",
            "Cần xem hoặc hỏi trước khi mua: gọi hotline 1900 6868 (8:00 – 21:00), điều dưỡng sẽ tư vấn.",
          ],
        },
        {
          heading: "Khi có cửa hàng",
          paragraphs: ["Nhà Bé sẽ cập nhật địa chỉ cửa hàng tại trang này ngay khi mở."],
        },
      ],
    },
    en: {
      title: "Our stores",
      intro:
        "Nhà Bé currently sells online and delivers nationwide; there is no physical store yet.",
      sections: [
        {
          heading: "How to shop",
          items: [
            "Order on the website and receive the goods at home.",
            "Want to ask before buying? Call 1900 6868 (8:00 – 21:00) and a nurse will advise you.",
          ],
        },
        {
          heading: "When we open a store",
          paragraphs: ["We will post its address on this page as soon as it opens."],
        },
      ],
    },
  },
  careers: {
    vi: {
      title: "Tuyển dụng",
      intro: "Nhà Bé là đội ngũ nhỏ, làm việc cho các mẹ và các bé.",
      sections: [
        {
          heading: "Vị trí đang mở",
          paragraphs: [
            "Hiện Nhà Bé chưa có vị trí tuyển dụng. Khi có, thông tin sẽ được đăng tại trang này.",
          ],
        },
        {
          heading: "Gửi hồ sơ trước",
          paragraphs: [
            "Nếu mẹ hoặc bạn quan tâm đến chăm sóc khách hàng, vận hành kho, nội dung hay công nghệ, hãy gửi giới thiệu ngắn và hồ sơ tới tuyendung@nhabe.vn. Nhà Bé sẽ liên hệ khi có vị trí phù hợp.",
          ],
        },
      ],
    },
    en: {
      title: "Careers",
      intro: "Nhà Bé is a small team working for mothers and babies.",
      sections: [
        {
          heading: "Open positions",
          paragraphs: [
            "There are no open positions right now. When there are, they will be posted on this page.",
          ],
        },
        {
          heading: "Send your details anyway",
          paragraphs: [
            "If you are interested in customer care, warehouse operations, content or technology, send a short introduction and your CV to tuyendung@nhabe.vn. We will get in touch when something fits.",
          ],
        },
      ],
    },
  },
  partnership: {
    vi: {
      title: "Liên hệ hợp tác",
      intro: "Nhà Bé luôn tìm những đối tác cùng chia sẻ cách làm cẩn trọng với sản phẩm cho bé.",
      sections: [
        {
          heading: "Chúng tôi quan tâm đến",
          items: [
            "Nhà sản xuất và nhà phân phối sản phẩm cho mẹ và bé, đặc biệt là hàng Việt Nam chất lượng cao.",
            "Chuyên gia dinh dưỡng, điều dưỡng, bác sĩ nhi muốn viết cẩm nang cho các mẹ.",
            "Đối tác vận chuyển, thanh toán và truyền thông phù hợp.",
          ],
        },
        {
          heading: "Cách liên hệ",
          items: [
            "Email: hoptac@nhabe.vn, kèm giới thiệu ngắn, sản phẩm hoặc dịch vụ và giấy tờ công bố nếu có.",
            "Hoặc gọi hotline 1900 6868 (8:00 – 21:00) để được chuyển đến bộ phận phù hợp.",
          ],
        },
      ],
    },
    en: {
      title: "Partnerships",
      intro:
        "Nhà Bé is always looking for partners who share its careful approach to products for babies.",
      sections: [
        {
          heading: "We are interested in",
          items: [
            "Makers and distributors of products for mothers and babies, especially high-quality Vietnamese goods.",
            "Nutritionists, nurses and pediatricians who want to write guides for mothers.",
            "Suitable shipping, payment and media partners.",
          ],
        },
        {
          heading: "How to reach us",
          items: [
            "Email hoptac@nhabe.vn with a short introduction, your products or services and registration papers if you have them.",
            "Or call 1900 6868 (8:00 – 21:00) to be put through to the right team.",
          ],
        },
      ],
    },
  },
};
