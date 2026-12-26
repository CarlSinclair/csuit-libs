(function () {
  'use strict';

  function fmt(root, cents) {
    var cur = root.getAttribute('data-currency') || 'USD';
    var lang = root.getAttribute('data-lang') || undefined;
    try {
      return new Intl.NumberFormat(lang, { style: 'currency', currency: cur, currencyDisplay: cur === 'USD' ? 'narrowSymbol' : 'symbol' }).format(cents / 100);
    } catch (err) {
      console.error('planpicker: cannot format price', cur, err);
      return (cents / 100).toFixed(2) + ' ' + cur;
    }
  }

  function isYear(root) {
    var on = root.querySelector('[data-pp-interval]:checked');
    return !!on && on.value === 'year';
  }

  function markCovered(boxes) {
    var covered = {};
    boxes.forEach(function (b) {
      if (!b.checked) { return; }
      (b.getAttribute('data-covers') || '').split(',').forEach(function (k) {
        if (k) { covered[k] = true; }
      });
    });
    boxes.forEach(function (b) {
      var on = covered[b.getAttribute('data-key')] === true;
      if (on === b.disabled) { return; }
      if (on) {
        b.setAttribute('data-was', b.checked ? '1' : '0');
        b.checked = true;
      } else {
        b.checked = b.getAttribute('data-was') === '1';
      }
      b.disabled = on;
      var row = b.closest('.pp-addon');
      if (row) { row.classList.toggle('is-covered', on); }
    });
  }

  function update(root) {
    var year = isYear(root);
    root.querySelectorAll('[data-pp-card]').forEach(function (card) {
      markCovered(card.querySelectorAll('[data-pp-addon]'));
    });
    markCovered(root.querySelectorAll('[data-pp-shared] [data-pp-addon]'));
    root.querySelectorAll('[data-pp-interval-field]').forEach(function (f) {
      f.value = year ? 'year' : 'month';
    });
    root.querySelectorAll('[data-pp-card]').forEach(function (card) {
      var total = parseInt(card.getAttribute(year ? 'data-annual' : 'data-monthly'), 10) || 0;
      var included = (card.getAttribute('data-includes') || '').split(',');
      card.querySelectorAll('[data-pp-addon]:checked:not(:disabled)').forEach(function (a) {
        total += parseInt(a.getAttribute(year ? 'data-annual' : 'data-monthly'), 10) || 0;
      });
      root.querySelectorAll('[data-pp-shared] [data-pp-addon]:checked:not(:disabled)').forEach(function (a) {
        if (included.indexOf(a.getAttribute('data-key')) === -1) {
          total += parseInt(a.getAttribute(year ? 'data-annual' : 'data-monthly'), 10) || 0;
        }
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
    root.addEventListener('change', function () {
      update(root);
    });
    root.addEventListener('click', function (e) {
      var link = e.target && e.target.closest ? e.target.closest('[data-pp-open]') : null;
      if (!link) { return; }
      var dlg = document.getElementById((link.getAttribute('href') || '').slice(1));
      if (dlg && dlg.showModal) {
        e.preventDefault();
        dlg.showModal();
      }
    });
    root.querySelectorAll('dialog.pp-modal').forEach(function (dlg) {
      dlg.querySelectorAll('details.pp-part').forEach(function (part) {
        part.addEventListener('toggle', function () {
          var video = part.querySelector('video');
          if (!video) { return; }
          if (!part.open) { video.pause(); return; }
          video.play().catch(function (err) { console.warn('planpicker: video did not start', err); });
        });
      });
      dlg.addEventListener('close', function () {
        dlg.querySelectorAll('video').forEach(function (v) { v.pause(); });
        dlg.querySelectorAll('details[open]').forEach(function (d) { d.open = false; });
      });
      dlg.addEventListener('click', function (e) {
        if (e.target === dlg) { dlg.close(); }
      });
    });
    root.querySelectorAll('.pp-form').forEach(function (form) {
      form.addEventListener('submit', function () {
        form.querySelectorAll('[data-pp-gen]').forEach(function (n) { n.remove(); });
        var card = form.closest('[data-pp-card]');
        var included = card ? (card.getAttribute('data-includes') || '').split(',') : [];
        root.querySelectorAll('[data-pp-shared] [data-pp-addon]:checked:not(:disabled)').forEach(function (a) {
          var key = a.getAttribute('data-key');
          if (included.indexOf(key) !== -1) { return; }
          var h = document.createElement('input');
          h.type = 'hidden';
          h.name = 'addons';
          h.value = key;
          h.setAttribute('data-pp-gen', '1');
          form.appendChild(h);
        });
      });
    });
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
