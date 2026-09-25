(function () {
  var PRODUCTS = [
    { id: 'p1', name: 'Sữa công thức số 1 hữu cơ 800g', brand: 'Vinamilk Organic', age: '0–6 tháng', ages: ['0-6'], price: 629000, oldPrice: 719000, rating: '4.9', reviews: 312, vietnam: true },
    { id: 'p2', name: 'Tã dán siêu mềm size NB 60 miếng', brand: 'Bobby', age: '0–6 tháng', ages: ['0-6'], price: 245000, oldPrice: 289000, rating: '4.8', reviews: 528, vietnam: true },
    { id: 'p3', name: 'Bộ bodysuit cotton organic 3 chiếc', brand: 'Nhà Bé Basics', age: '6–12 tháng', ages: ['6-12'], price: 319000, oldPrice: 389000, rating: '4.9', reviews: 176, vietnam: true },
    { id: 'p4', name: 'Bộ dụng cụ ăn dặm silicone 6 món', brand: 'Moby Baby', age: '6–12 tháng', ages: ['6-12'], price: 389000, oldPrice: 450000, rating: '4.7', reviews: 94, vietnam: false },
    { id: 'p5', name: 'Xe chòi chân gỗ tự nhiên', brand: 'Winwintoys', age: '1–3 tuổi', ages: ['1-3'], price: 765000, oldPrice: 890000, rating: '4.9', reviews: 203, vietnam: true },
    { id: 'p6', name: 'Sữa tắm gội thảo mộc dịu nhẹ 500ml', brand: 'Cỏ Mềm', age: '1–3 tuổi', ages: ['1-3', '0-6', '6-12'], price: 198000, oldPrice: 235000, rating: '4.8', reviews: 441, vietnam: true },
    { id: 'p7', name: 'Bộ xếp hình gỗ 60 chi tiết', brand: 'Tobi Wood', age: '3–6 tuổi', ages: ['3-6'], price: 429000, oldPrice: 520000, rating: '4.8', reviews: 128, vietnam: true },
    { id: 'p8', name: 'Balo mẫu giáo chống gù chống thấm', brand: 'Kitty Kids', age: '3–6 tuổi', ages: ['3-6'], price: 359000, oldPrice: 429000, rating: '4.7', reviews: 87, vietnam: false }
  ];

  var grid = document.getElementById('product-grid');
  var filterBar = document.getElementById('age-filters');
  var vnd = window.NhaBeCart.vnd;

  function cardHTML(p) {
    return (
      '<div class="product-card hover-lift">' +
        '<div class="product-media">' +
          '<div class="ph-box" style="position:absolute;inset:0;border-radius:0"><div class="ph">Ảnh sản phẩm nền kem</div></div>' +
          '<div class="product-badges">' +
            '<span class="badge badge-safe">An toàn cho bé</span>' +
            (p.vietnam ? '<span class="badge badge-vn">Hàng Việt Nam CLC</span>' : '') +
          '</div>' +
        '</div>' +
        '<div class="product-body">' +
          '<span class="badge badge-age" style="align-self:flex-start">' + p.age + '</span>' +
          '<a href="product.html" class="product-title">' + p.name + '</a>' +
          '<div class="product-brand">' + p.brand + '</div>' +
          '<div class="product-rating"><svg width="15" height="15" viewBox="0 0 24 24" fill="#F5B547"><path d="M12 3.5l2.6 5.3 5.9.9-4.3 4.1 1 5.8-5.2-2.7-5.2 2.7 1-5.8L3.5 9.7l5.9-.9z" /></svg>' + p.rating + ' · ' + p.reviews + ' đánh giá</div>' +
          '<div class="product-foot">' +
            '<div><div class="product-price">' + vnd(p.price) + '</div><div class="product-old-price">' + vnd(p.oldPrice) + '</div></div>' +
            '<button class="add-btn" data-id="' + p.id + '" data-name="' + p.name.replace(/"/g, '&quot;') + '" data-brand="' + p.brand + '" data-age="' + p.age + '" data-price="' + p.price + '" aria-label="Thêm vào giỏ">' +
              '<svg width="19" height="19" viewBox="0 0 24 24" fill="none" stroke="#8C7A70" stroke-width="1.9" stroke-linecap="round"><path d="M12 5v14M5 12h14" /></svg>' +
            '</button>' +
          '</div>' +
        '</div>' +
      '</div>'
    );
  }

  function render(age) {
    var items = age === 'all' ? PRODUCTS : PRODUCTS.filter(function (p) { return p.ages.indexOf(age) !== -1; });
    grid.innerHTML = items.map(cardHTML).join('');
  }

  filterBar.addEventListener('click', function (e) {
    var btn = e.target.closest('.pill-btn');
    if (!btn) return;
    filterBar.querySelectorAll('.pill-btn').forEach(function (b) { b.classList.remove('active'); });
    btn.classList.add('active');
    render(btn.dataset.age);
  });

  grid.addEventListener('click', function (e) {
    var btn = e.target.closest('.add-btn');
    if (!btn) return;
    window.NhaBeCart.add({
      id: btn.dataset.id,
      name: btn.dataset.name,
      brand: btn.dataset.brand,
      variant: '',
      age: btn.dataset.age,
      unit: Number(btn.dataset.price)
    }, 1);
  });

  render('all');

  var newsletterForm = document.getElementById('newsletter-form');
  if (newsletterForm) {
    newsletterForm.addEventListener('submit', function (e) {
      e.preventDefault();
      var btn = newsletterForm.querySelector('button');
      btn.textContent = 'Đã đăng ký ♥';
      btn.disabled = true;
    });
  }
})();
