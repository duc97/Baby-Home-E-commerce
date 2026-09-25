(function () {
  var Cart = window.NhaBeCart;
  var vnd = Cart.vnd;
  var FREE_SHIP_AT = 399000;
  var PROMO_CODE = 'NHABE50';
  var PROMO_DISCOUNT = 50000;

  var itemsEl = document.getElementById('cart-items');
  var emptyEl = document.getElementById('cart-empty');
  var itemCountEl = document.getElementById('item-count');
  var freeshipNote = document.getElementById('freeship-note');
  var freeshipBar = document.getElementById('freeship-bar');
  var promoInput = document.getElementById('promo-input');
  var promoApply = document.getElementById('promo-apply');
  var paymentBar = document.getElementById('payment-bar');
  var placeOrderBtn = document.getElementById('place-order');

  var promoApplied = false;
  var ordered = false;

  function itemHTML(it) {
    return (
      '<div class="cart-line" data-id="' + it.id + '" style="display:flex;gap:18px;flex-wrap:wrap;align-items:center;padding-bottom:18px;border-bottom:1px solid var(--border-4)">' +
        '<div class="ph-box sm-radius" style="width:104px;height:104px;flex-shrink:0"><div class="ph">Ảnh</div></div>' +
        '<div style="flex:1 1 220px;min-width:180px;display:flex;flex-direction:column;gap:7px">' +
          '<a href="product.html" style="font-size:16px;font-weight:700;color:#4A3B36;line-height:1.4;text-wrap:pretty">' + it.name + '</a>' +
          '<div style="font-size:13px;color:#8C7A70;font-weight:600">' + it.brand + (it.variant ? ' · ' + it.variant : '') + '</div>' +
          '<div class="flex-wrap-gap">' +
            '<span class="badge badge-age">' + it.age + '</span>' +
            '<span class="badge badge-safe">Còn hàng</span>' +
          '</div>' +
        '</div>' +
        '<div style="display:flex;align-items:center;gap:6px;background:var(--cream);border-radius:999px;padding:5px">' +
          '<button class="qty-btn line-dec" style="background:#fff">−</button>' +
          '<span style="min-width:28px;text-align:center;font-size:15px;font-weight:700">' + it.qty + '</span>' +
          '<button class="qty-btn line-inc" style="background:#fff">+</button>' +
        '</div>' +
        '<div style="min-width:120px;text-align:right">' +
          '<div class="product-price" style="font-size:19px">' + vnd(it.unit * it.qty) + '</div>' +
          '<button class="line-remove" style="background:none;border:none;padding:0;margin-top:4px;font-size:13px;font-weight:600;color:#B4A196;cursor:pointer">Xoá</button>' +
        '</div>' +
      '</div>'
    );
  }

  function render() {
    var items = Cart.get();
    itemCountEl.textContent = items.length + ' sản phẩm';
    itemsEl.style.display = items.length ? 'flex' : 'none';
    emptyEl.style.display = items.length ? 'none' : 'block';
    itemsEl.innerHTML = items.map(itemHTML).join('');

    var subtotal = items.reduce(function (a, it) { return a + it.unit * it.qty; }, 0);
    var shipping = subtotal >= FREE_SHIP_AT || subtotal === 0 ? 0 : 30000;
    var discount = promoApplied ? PROMO_DISCOUNT : 0;
    var total = Math.max(0, subtotal + shipping - discount);
    var pct = Math.min(100, Math.round((subtotal / FREE_SHIP_AT) * 100));

    freeshipNote.textContent = subtotal >= FREE_SHIP_AT
      ? 'Đơn của mẹ đã được miễn phí giao hàng.'
      : 'Mua thêm ' + vnd(FREE_SHIP_AT - subtotal) + ' để được miễn phí giao hàng.';
    freeshipBar.style.width = pct + '%';

    document.getElementById('sum-subtotal').textContent = vnd(subtotal);
    document.getElementById('sum-shipping').textContent = shipping === 0 ? 'Miễn phí' : vnd(shipping);
    document.getElementById('sum-discount').textContent = discount ? '-' + vnd(discount) : '—';
    document.getElementById('sum-total').textContent = vnd(total);
    document.getElementById('sum-points').textContent = 'Đã bao gồm VAT · Tích ' + Math.round(total / 10000) + ' điểm Mẹ Bỉm';

    placeOrderBtn.textContent = ordered ? 'Đã gửi đơn hàng ♥' : 'Đặt hàng · ' + vnd(total);
    placeOrderBtn.disabled = items.length === 0;
  }

  itemsEl.addEventListener('click', function (e) {
    var line = e.target.closest('.cart-line');
    if (!line) return;
    var id = line.dataset.id;
    if (e.target.closest('.line-inc')) Cart.changeQty(id, 1);
    else if (e.target.closest('.line-dec')) Cart.changeQty(id, -1);
    else if (e.target.closest('.line-remove')) Cart.remove(id);
    else return;
    render();
  });

  promoApply.addEventListener('click', function () {
    if (promoInput.value.trim().toUpperCase() === PROMO_CODE) {
      promoApplied = true;
      promoApply.textContent = 'Đã áp dụng';
    } else {
      promoInput.placeholder = 'Mã không hợp lệ — thử NHABE50';
      promoInput.value = '';
    }
    render();
  });

  paymentBar.addEventListener('click', function (e) {
    var btn = e.target.closest('.pay-opt');
    if (!btn) return;
    paymentBar.querySelectorAll('.pay-opt').forEach(function (b) { b.classList.remove('active'); });
    btn.classList.add('active');
  });

  placeOrderBtn.addEventListener('click', function () {
    if (ordered || Cart.get().length === 0) return;
    ordered = true;
    render();
    Cart.save([]);
    setTimeout(function () {
      ordered = false;
      promoApplied = false;
      render();
    }, 2500);
  });

  render();
})();
