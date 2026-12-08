(function () {
  var menu = document.getElementById('account-menu');
  var panels = document.querySelectorAll('.tab-panel');

  menu.addEventListener('click', function (e) {
    var btn = e.target.closest('.menu-btn');
    if (!btn) return;
    menu.querySelectorAll('.menu-btn').forEach(function (b) { b.classList.remove('active'); });
    btn.classList.add('active');
    var tab = btn.dataset.tab;
    panels.forEach(function (p) { p.style.display = p.dataset.panel === tab ? '' : 'none'; });
  });

  var editBtn = document.getElementById('edit-toggle');
  var fields = document.getElementById('profile-fields');
  var editing = false;
  editBtn.addEventListener('click', function () {
    editing = !editing;
    editBtn.textContent = editing ? 'Lưu thay đổi' : 'Chỉnh sửa';
    fields.querySelectorAll('input').forEach(function (input) {
      if (editing) input.removeAttribute('readonly');
      else input.setAttribute('readonly', 'readonly');
    });
  });

  var prefs = document.getElementById('prefs');
  prefs.addEventListener('click', function (e) {
    var toggle = e.target.closest('.toggle');
    if (!toggle) return;
    toggle.classList.toggle('on');
  });

  var logoutBtn = document.getElementById('logout-btn');
  logoutBtn.addEventListener('click', function () {
    window.location.href = 'index.html';
  });
})();
