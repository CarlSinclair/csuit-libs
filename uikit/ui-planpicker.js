(function () {
  'use strict';

  function fmt(root, cents) {
    var cur = root.getAttribute('data-currency') || 'USD';
    var lang = root.getAttribute('data-lang') || undefined;
    try {
      return new Intl.NumberFormat(lang, { style: 'currency', currency: cur }).format(cents / 100);
    } catch (err) {
      console.error('planpicker: cannot format price', cur, err);
      return (cents / 100).toFixed(2) + ' ' + cur;
    }
  }

  function isYear(root) {
    var on = root.querySelector('[data-pp-interval]:checked');
    return !!on && on.value === 'year';
  }

  function update(root) {
    var year = isYear(root);
    root.querySelectorAll('[data-pp-interval-field]').forEach(function (f) {
      f.value = year ? 'year' : 'month';
    });
    root.querySelectorAll('[data-pp-card]').forEach(function (card) {
      var total = parseInt(card.getAttribute(year ? 'data-annual' : 'data-monthly'), 10) || 0;
      card.querySelectorAll('[data-pp-addon]:checked').forEach(function (a) {
        total += parseInt(a.getAttribute(year ? 'data-annual' : 'data-monthly'), 10) || 0;
      });
      var qty = card.querySelector('[data-pp-qty]');
      if (qty) {
        var included = parseInt(card.getAttribute('data-unit-included'), 10) || 0;
        var n = parseInt(qty.value, 10);
        if (isNaN(n) || n < included) { n = included; }
        total += (n - included) * (parseInt(card.getAttribute(year ? 'data-unit-annual' : 'data-unit-monthly'), 10) || 0);
      }
      var out = card.querySelector('[data-pp-total]');
      if (out) {
        out.setAttribute('data-cents', String(total));
        out.textContent = fmt(root, total);
      }
    });
  }

  function format(root) {
    root.querySelectorAll('[data-cents]').forEach(function (el) {
      var c = parseInt(el.getAttribute('data-cents'), 10);
      if (isNaN(c)) { return; }
      var plus = el.parentNode && el.parentNode.classList && (el.classList.contains('pp-m') || el.classList.contains('pp-y'));
      el.textContent = (plus ? '+' : '') + fmt(root, c);
    });
  }

  function init(root) {
    if (root.getAttribute('data-pp-ready') === '1') { return; }
    root.setAttribute('data-pp-ready', '1');
    format(root);
    root.addEventListener('change', function () { update(root); });
    root.addEventListener('input', function (e) {
      if (e.target && e.target.matches('[data-pp-qty]')) { update(root); }
    });
    update(root);
  }

  function boot() {
    document.querySelectorAll('[data-pp]').forEach(init);
  }

  document.addEventListener('ui:page', boot);
  if (document.readyState === 'loading') {
    document.addEventListener('DOMContentLoaded', boot);
  } else {
    boot();
  }
}());
