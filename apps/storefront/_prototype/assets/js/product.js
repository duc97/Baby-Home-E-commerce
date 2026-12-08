(function () {
  var vnd = window.NhaBeCart.vnd;
  var PRODUCT_ID = 'p1';
  var PRODUCT_NAME = 'Sữa công thức số 1 hữu cơ 800g';
  var PRODUCT_BRAND = 'Vinamilk Organic';
  var PRODUCT_AGE = '0–6 tháng';

  var TABS = {
    mota: { title: 'Dinh dưỡng cho 6 tháng đầu đời', paragraphs: [
      'Sữa công thức số 1 hữu cơ được sản xuất từ nguồn sữa bò hữu cơ đạt chuẩn Organic châu Âu, dành cho bé từ 0 đến 6 tháng tuổi khi mẹ không đủ sữa hoặc cần bổ sung.',
      'Công thức bổ sung HMO, DHA và ARA theo tỉ lệ khuyến nghị của Viện Dinh dưỡng Quốc gia, hỗ trợ phát triển não bộ và thị giác trong giai đoạn vàng đầu đời.',
      'Đạm whey thủy phân một phần giúp bé dễ tiêu hóa, giảm tình trạng đầy hơi và táo bón thường gặp khi chuyển sang sữa công thức.'
    ] },
    thanhphan: { title: 'Bảng thành phần công khai', paragraphs: [
      'Sữa bò hữu cơ (72%), lactose hữu cơ, dầu thực vật hữu cơ (hướng dương, hạt cải, dừa), whey protein cô đặc, HMO 2’-FL, DHA từ tảo biển, ARA.',
      'Vitamin và khoáng chất: A, D3, E, K1, B1, B2, B6, B12, C, canxi, sắt, kẽm, i-ốt, selen, axit folic.',
      'Không chứa đường mía bổ sung, không hương liệu tổng hợp, không chất bảo quản, không dầu cọ.'
    ] },
    huongdan: { title: 'Pha đúng cách cho bé', paragraphs: [
      'Rửa tay sạch và tiệt trùng bình sữa trước khi pha. Đun sôi nước rồi để nguội đến khoảng 40–50°C.',
      'Đong nước theo bảng hướng dẫn trên hộp, thêm số thìa bột gạt ngang tương ứng, lắc nhẹ theo chiều tròn đến khi tan hoàn toàn.',
      'Cho bé dùng trong vòng 2 giờ sau khi pha. Đậy kín nắp, bảo quản nơi khô ráo và dùng hết trong 30 ngày kể từ khi mở hộp.'
    ] }
  };

  var REVIEWS = [
    { name: 'Chị Ngọc Anh', role: 'Mẹ bé Sóc, 4 tháng', quote: 'Bé nhà mình hợp sữa này, không bị táo. Pha tan nhanh, không vón cục. Mua ở Nhà Bé được kiểm tra date trước khi giao nên rất yên tâm.' },
    { name: 'Chị Hải Yến', role: 'Mẹ bé Nghé, 2 tháng', quote: 'Mình so giá vài nơi thì đây rẻ hơn khoảng 60k mà vẫn có tem chống giả. Hộp giao tới nguyên seal, gói chống sốc kỹ.' },
    { name: 'Chị Thanh Trúc', role: 'Mẹ bé Xoài, 5 tháng', quote: 'Được điều dưỡng tư vấn liều lượng theo cân nặng của bé trước khi mua, mình thấy rất chu đáo. Sẽ mua lại combo 2 hộp.' }
  ];

  var qty = 1;
  var unitPrice = 629000;
  var oldPrice = 719000;

  var qtyVal = document.getElementById('qty-val');
  var priceEl = document.getElementById('pd-price');
  var addBtn = document.getElementById('add-to-cart');
  var buyNowBtn = document.getElementById('buy-now');
  var variantBar = document.getElementById('variant-bar');
  var tabBar = document.getElementById('tab-bar');
  var tabPanel = document.getElementById('tab-panel');

  document.getElementById('qty-inc').addEventListener('click', function () {
    qty += 1;
    qtyVal.textContent = qty;
  });
  document.getElementById('qty-dec').addEventListener('click', function () {
    qty = Math.max(1, qty - 1);
    qtyVal.textContent = qty;
  });

  variantBar.addEventListener('click', function (e) {
    var btn = e.target.closest('.variant-btn');
    if (!btn) return;
    variantBar.querySelectorAll('.variant-btn').forEach(function (b) { b.classList.remove('active'); });
    btn.classList.add('active');
    unitPrice = Number(btn.dataset.price);
    oldPrice = Number(btn.dataset.old);
    priceEl.textContent = vnd(unitPrice);
  });

  addBtn.addEventListener('click', function () {
    window.NhaBeCart.add({
      id: PRODUCT_ID,
      name: PRODUCT_NAME,
      brand: PRODUCT_BRAND,
      variant: variantBar.querySelector('.variant-btn.active').textContent,
      age: PRODUCT_AGE,
      unit: unitPrice
    }, qty);
    addBtn.textContent = 'Đã thêm vào giỏ ♥';
    setTimeout(function () { addBtn.textContent = 'Thêm vào giỏ'; }, 2000);
  });

  buyNowBtn.addEventListener('click', function () {
    window.NhaBeCart.add({
      id: PRODUCT_ID,
      name: PRODUCT_NAME,
      brand: PRODUCT_BRAND,
      variant: variantBar.querySelector('.variant-btn.active').textContent,
      age: PRODUCT_AGE,
      unit: unitPrice
    }, qty);
  });

  function textPanel(key) {
    var t = TABS[key];
    return (
      '<h3 style="font-size:24px;margin:0 0 14px">' + t.title + '</h3>' +
      t.paragraphs.map(function (p) {
        return '<p style="font-size:16px;line-height:1.8;color:#5C4B42;margin:0 0 14px;max-width:820px;text-wrap:pretty">' + p + '</p>';
      }).join('')
    );
  }

  function reviewsPanel() {
    return (
      '<div class="grid" style="grid-template-columns:repeat(auto-fit,minmax(280px,1fr))">' +
        REVIEWS.map(function (r) {
          return (
            '<div style="background:var(--cream);border-radius:22px;padding:24px">' +
              '<div style="display:flex;align-items:center;gap:12px;margin-bottom:14px">' +
                '<div class="ph-box circle" style="width:46px;height:46px;flex-shrink:0"><div class="ph">Ảnh</div></div>' +
                '<div><div style="font-size:14.5px;font-weight:700;color:#4A3B36">' + r.name + '</div><div style="font-size:12.5px;color:#8C7A70;font-weight:600">' + r.role + '</div></div>' +
              '</div>' +
              '<p style="font-size:14.5px;line-height:1.7;color:#5C4B42;margin:0;text-wrap:pretty">' + r.quote + '</p>' +
            '</div>'
          );
        }).join('') +
      '</div>'
    );
  }

  function renderTab(key) {
    tabPanel.innerHTML = key === 'danhgia' ? reviewsPanel() : textPanel(key);
  }

  tabBar.addEventListener('click', function (e) {
    var btn = e.target.closest('.pill-btn');
    if (!btn) return;
    tabBar.querySelectorAll('.pill-btn').forEach(function (b) { b.classList.remove('active'); });
    btn.classList.add('active');
    renderTab(btn.dataset.tab);
  });

  renderTab('mota');
})();
