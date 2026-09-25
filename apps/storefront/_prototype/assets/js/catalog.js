(function () {
  var ALL = [
    { id: 'p1', name: 'Sữa công thức số 1 hữu cơ 800g', brand: 'Vinamilk Organic', age: '0–6 tháng', ages: ['0-6'], cat: 'sua', price: 629000, oldPrice: 719000, rating: '4.9', sold: 2100, vietnam: true, organic: true, bpafree: false },
    { id: 'p2', name: 'Tã dán siêu mềm size NB 60 miếng', brand: 'Bobby', age: '0–6 tháng', ages: ['0-6'], cat: 'ta', price: 245000, oldPrice: 289000, rating: '4.8', sold: 3400, vietnam: true, organic: false, bpafree: false },
    { id: 'p9', name: 'Khăn sữa cotton 10 chiếc', brand: 'Nhà Bé Basics', age: '0–6 tháng', ages: ['0-6'], cat: 'ta', price: 89000, oldPrice: 119000, rating: '4.7', sold: 5200, vietnam: true, organic: false, bpafree: false },
    { id: 'p3', name: 'Bộ bodysuit cotton organic 3 chiếc', brand: 'Nhà Bé Basics', age: '6–12 tháng', ages: ['6-12'], cat: 'quanao', price: 319000, oldPrice: 389000, rating: '4.9', sold: 980, vietnam: true, organic: true, bpafree: false },
    { id: 'p4', name: 'Bộ dụng cụ ăn dặm silicone 6 món', brand: 'Moby Baby', age: '6–12 tháng', ages: ['6-12'], cat: 'andam', price: 389000, oldPrice: 450000, rating: '4.7', sold: 640, vietnam: false, organic: false, bpafree: true },
    { id: 'p10', name: 'Ghế ăn dặm gấp gọn có đai', brand: 'Moby Baby', age: '6–12 tháng', ages: ['6-12'], cat: 'andam', price: 1150000, oldPrice: 1390000, rating: '4.8', sold: 410, vietnam: false, organic: false, bpafree: false },
    { id: 'p5', name: 'Xe chòi chân gỗ tự nhiên', brand: 'Winwintoys', age: '1–3 tuổi', ages: ['1-3'], cat: 'dochoi', price: 765000, oldPrice: 890000, rating: '4.9', sold: 720, vietnam: true, organic: false, bpafree: false },
    { id: 'p6', name: 'Sữa tắm gội thảo mộc dịu nhẹ 500ml', brand: 'Cỏ Mềm', age: '1–3 tuổi', ages: ['1-3', '0-6'], cat: 'ta', price: 198000, oldPrice: 235000, rating: '4.8', sold: 4100, vietnam: true, organic: false, bpafree: false },
    { id: 'p7', name: 'Bộ xếp hình gỗ 60 chi tiết', brand: 'Tobi Wood', age: '3–6 tuổi', ages: ['3-6'], cat: 'dochoi', price: 429000, oldPrice: 520000, rating: '4.8', sold: 530, vietnam: true, organic: false, bpafree: false },
    { id: 'p8', name: 'Balo mẫu giáo chống gù chống thấm', brand: 'Kitty Kids', age: '3–6 tuổi', ages: ['3-6'], cat: 'quanao', price: 359000, oldPrice: 429000, rating: '4.7', sold: 290, vietnam: false, organic: false, bpafree: false },
    { id: 'p11', name: 'Sữa bầu vị vani ít ngọt 900g', brand: 'Vinamilk Dielac', age: 'Mẹ bầu', ages: ['bau'], cat: 'sua', price: 452000, oldPrice: 520000, rating: '4.8', sold: 1600, vietnam: true, organic: false, bpafree: false },
    { id: 'p12', name: 'Máy hút sữa điện đôi êm ái', brand: 'Fatzbaby', age: 'Mẹ sau sinh', ages: ['bau'], cat: 'sua', price: 1890000, oldPrice: 2290000, rating: '4.9', sold: 870, vietnam: true, organic: false, bpafree: false }
  ];

  var vnd = window.NhaBeCart.vnd;
  var grid = document.getElementById('product-grid');
  var shownCount = document.getElementById('shown-count');
  var filters = document.getElementById('filters');
  var sortBar = document.getElementById('sort-bar');
  var sort = 'hot';

  function priceBand(price) {
    if (price < 200000) return 'g1';
    if (price < 500000) return 'g2';
    if (price <= 1000000) return 'g3';
    return 'g4';
  }

  function picked(group) {
    return Array.prototype.map.call(
      filters.querySelectorAll('[data-group="' + group + '"] input:checked'),
      function (el) { return el.value; }
    );
  }

  function cardHTML(p) {
    return (
      '<a href="product.html" class="product-card hover-lift" style="text-decoration:none">' +
        '<div class="product-media">' +
          '<div class="ph-box" style="position:absolute;inset:0;border-radius:0"><div class="ph">Ảnh sản phẩm</div></div>' +
          '<div class="product-badges">' +
            '<span class="badge badge-safe">An toàn cho bé</span>' +
            (p.vietnam ? '<span class="badge badge-vn">Hàng Việt Nam CLC</span>' : '') +
          '</div>' +
        '</div>' +
        '<div class="product-body">' +
          '<span class="badge badge-age" style="align-self:flex-start">' + p.age + '</span>' +
          '<div class="product-title">' + p.name + '</div>' +
          '<div class="product-brand">' + p.brand + ' · ★ ' + p.rating + '</div>' +
          '<div class="product-foot">' +
            '<div><div class="product-price">' + vnd(p.price) + '</div><div class="product-old-price">' + vnd(p.oldPrice) + '</div></div>' +
            '<span class="add-btn" data-id="' + p.id + '" data-name="' + p.name.replace(/"/g, '&quot;') + '" data-brand="' + p.brand + '" data-age="' + p.age + '" data-price="' + p.price + '" aria-label="Thêm vào giỏ">' +
              '<svg width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="#8C7A70" stroke-width="1.9" stroke-linecap="round"><path d="M12 5v14M5 12h14" /></svg>' +
            '</span>' +
          '</div>' +
        '</div>' +
      '</a>'
    );
  }

  function render() {
    var ageSel = picked('age');
    var catSel = picked('cat');
    var giaSel = picked('gia');
    var certSel = picked('chungnhan');

    var items = ALL.filter(function (p) {
      var okAge = !ageSel.length || ageSel.some(function (a) { return p.ages.indexOf(a) !== -1; });
      var okCat = !catSel.length || catSel.indexOf(p.cat) !== -1;
      var okGia = !giaSel.length || giaSel.indexOf(priceBand(p.price)) !== -1;
      var okCert = !certSel.length || certSel.some(function (c) {
        if (c === 'organic') return p.organic;
        if (c === 'vnclc') return p.vietnam;
        if (c === 'bpafree') return p.bpafree;
        return false;
      });
      return okAge && okCat && okGia && okCert;
    });

    if (sort === 'thap') items = items.slice().sort(function (a, b) { return a.price - b.price; });
    if (sort === 'cao') items = items.slice().sort(function (a, b) { return b.price - a.price; });
    if (sort === 'hot') items = items.slice().sort(function (a, b) { return b.sold - a.sold; });

    shownCount.textContent = items.length;
    grid.innerHTML = items.map(cardHTML).join('') || '<p style="color:#8C7A70;font-weight:600;grid-column:1/-1">Không có sản phẩm phù hợp với bộ lọc mẹ đã chọn.</p>';
  }

  filters.addEventListener('change', render);

  sortBar.addEventListener('click', function (e) {
    var btn = e.target.closest('.pill-btn');
    if (!btn) return;
    sortBar.querySelectorAll('.pill-btn').forEach(function (b) { b.classList.remove('active'); });
    btn.classList.add('active');
    sort = btn.dataset.sort;
    render();
  });

  grid.addEventListener('click', function (e) {
    var btn = e.target.closest('.add-btn');
    if (!btn) return;
    e.preventDefault();
    e.stopPropagation();
    window.NhaBeCart.add({
      id: btn.dataset.id,
      name: btn.dataset.name,
      brand: btn.dataset.brand,
      variant: '',
      age: btn.dataset.age,
      unit: Number(btn.dataset.price)
    }, 1);
  });

  render();
})();
