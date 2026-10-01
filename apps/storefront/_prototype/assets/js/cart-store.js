/* Nhà Bé — shared cart state (localStorage), used by every page. */
(function () {
  var STORAGE_KEY = 'nhabe_cart_v1';

  var DEFAULT_ITEMS = [
    { id: 'p1', name: 'Sữa công thức số 1 hữu cơ 800g', brand: 'Vinamilk Organic', variant: 'Hộp 800g', age: '0–6 tháng', unit: 629000, qty: 2 },
    { id: 'p2', name: 'Tã dán siêu mềm size NB 60 miếng', brand: 'Bobby', variant: 'Size NB', age: '0–6 tháng', unit: 245000, qty: 1 },
    { id: 'p6', name: 'Sữa tắm gội thảo mộc dịu nhẹ 500ml', brand: 'Cỏ Mềm', variant: 'Chai 500ml', age: '0–3 tuổi', unit: 198000, qty: 1 }
  ];

  function read() {
    try {
      var raw = localStorage.getItem(STORAGE_KEY);
      if (!raw) return null;
      var parsed = JSON.parse(raw);
      return Array.isArray(parsed) ? parsed : null;
    } catch (e) {
      return null;
    }
  }

  function save(items) {
    try {
      localStorage.setItem(STORAGE_KEY, JSON.stringify(items));
    } catch (e) {
      /* storage unavailable (private mode, quota) — cart just won't persist */
    }
    updateBadges(items);
    return items;
  }

  function get() {
    var items = read();
    if (items === null) {
      items = DEFAULT_ITEMS.slice();
      save(items);
    }
    return items;
  }

  function count(items) {
    items = items || get();
    return items.reduce(function (sum, it) { return sum + it.qty; }, 0);
  }

  function add(item, qty) {
    qty = qty || 1;
    var items = get();
    var existing = items.find(function (it) { return it.id === item.id; });
    if (existing) {
      existing.qty += qty;
    } else {
      items.push(Object.assign({}, item, { qty: qty }));
    }
    return save(items);
  }

  function setQty(id, qty) {
    var items = get();
    items = items.map(function (it) {
      return it.id === id ? Object.assign({}, it, { qty: Math.max(1, qty) }) : it;
    });
    return save(items);
  }

  function changeQty(id, delta) {
    var items = get();
    var it = items.find(function (x) { return x.id === id; });
    if (!it) return items;
    return setQty(id, it.qty + delta);
  }

  function remove(id) {
    var items = get().filter(function (it) { return it.id !== id; });
    return save(items);
  }

  function vnd(n) {
    return n.toLocaleString('vi-VN') + '₫';
  }

  function updateBadges(items) {
    items = items || read() || DEFAULT_ITEMS;
    var n = count(items);
    document.querySelectorAll('[data-cart-count]').forEach(function (el) {
      el.textContent = 'Giỏ · ' + n;
    });
  }

  document.addEventListener('DOMContentLoaded', function () {
    updateBadges();
  });

  window.NhaBeCart = { get: get, save: save, count: count, add: add, setQty: setQty, changeQty: changeQty, remove: remove, vnd: vnd, updateBadges: updateBadges };
})();
