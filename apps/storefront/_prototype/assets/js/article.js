(function () {
  var form = document.getElementById('newsletter-form');
  if (!form) return;
  form.addEventListener('submit', function (e) {
    e.preventDefault();
    var btn = form.querySelector('button');
    btn.textContent = 'Đã đăng ký ♥';
    btn.disabled = true;
  });
})();
