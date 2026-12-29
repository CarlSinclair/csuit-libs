(function () {
  'use strict';

  if (window.uiFieldsReady) return;
  window.uiFieldsReady = true;

  function qsa(root, sel) {
    return Array.prototype.slice.call(root.querySelectorAll(sel));
  }

  function optionFor(input) {
    var list = input.list;
    if (!list) return null;
    var v = input.value.trim().toLowerCase();
    if (!v) return null;
    var found = null;
    qsa(list, 'option').forEach(function (o) {
      if (!found && o.value.trim().toLowerCase() === v) found = o;
    });
    return found;
  }

  function flagUnknown(input) {
    var msg = input.getAttribute('data-invalid-msg') || '';
    if (input.value.trim() && !optionFor(input)) input.setCustomValidity(msg || 'invalid');
    else input.setCustomValidity('');
  }

  function addChip(field, input, opt) {
    var id = opt.getAttribute('data-id');
    var name = input.getAttribute('data-name');
    var dup = qsa(field, '.tokenfield-chip').some(function (c) { return c.getAttribute('data-id') === id; });
    if (!dup) {
      var chip = document.createElement('span');
      chip.className = 'tokenfield-chip';
      chip.setAttribute('data-id', id);
      chip.appendChild(document.createTextNode(opt.value));
      var x = document.createElement('button');
      x.type = 'button';
      x.className = 'tokenfield-x';
      x.setAttribute('data-tokenfield-remove', '1');
      x.setAttribute('aria-label', field.getAttribute('data-remove-label') || '');
      x.textContent = '×';
      var h = document.createElement('input');
      h.type = 'hidden';
      h.name = name;
      h.value = id;
      chip.appendChild(x);
      chip.appendChild(h);
      Array.prototype.slice.call(opt.attributes).forEach(function (a) {
        if (a.name.indexOf('data-') === 0 && a.name !== 'data-id') chip.setAttribute(a.name, a.value);
      });
      var max = parseInt(field.getAttribute('data-max') || '0', 10);
      var chips = field.querySelector('.tokenfield-chips');
      while (max > 0 && chips.children.length >= max) chips.removeChild(chips.firstChild);
      chips.appendChild(chip);
      field.dispatchEvent(new CustomEvent('tokenfield:change', { bubbles: true }));
    }
    input.value = '';
    input.setCustomValidity('');
  }

  function clearBox(box) {
    qsa(box, '.tokenfield-chip').forEach(function (c) { c.remove(); });
    qsa(box, 'input').forEach(function (i) {
      if (i.type === 'checkbox' || i.type === 'radio') return;
      if (i.type === 'hidden') {
        if (i.hasAttribute('data-idfield-hidden')) i.value = '';
        return;
      }
      i.value = '';
      i.setCustomValidity('');
    });
  }

  function syncReveal(sw) {
    var box = document.getElementById(sw.getAttribute('data-reveal'));
    if (!box) return;
    box.hidden = !sw.checked;
    qsa(box, 'input,select,textarea').forEach(function (i) { i.disabled = !sw.checked; });
    if (!sw.checked) clearBox(box);
  }

  function syncWhen(form) {
    qsa(form, '[data-when-name]').forEach(function (box) {
      var name = box.getAttribute('data-when-name');
      var source = form.querySelector('select[name="' + name + '"], input[name="' + name + '"]:checked');
      var not = box.hasAttribute('data-when-not');
      var listed = !!source && (box.getAttribute(not ? 'data-when-not' : 'data-when-value') || '').split('|').indexOf(source.value) !== -1;
      var show = not ? !listed : listed;
      box.hidden = !show;
      if (!box.hasAttribute('data-when-keep')) qsa(box, 'input,select,textarea').forEach(function (i) { i.disabled = !show; });
    });
  }

  document.addEventListener('input', function (e) {
    var t = e.target;
    if (!t || !t.matches) return;
    if (t.matches('[data-tokenfield-input]')) {
      var field = t.closest('[data-tokenfield]');
      var opt = optionFor(t);
      if (field && opt) addChip(field, t, opt);
      else flagUnknown(t);
    } else if (t.matches('[data-idfield]')) {
      var hidden = document.getElementById(t.getAttribute('data-idfield'));
      var o = optionFor(t);
      if (hidden) hidden.value = o ? o.getAttribute('data-id') : '';
      flagUnknown(t);
    }
  });

  document.addEventListener('change', function (e) {
    var t = e.target;
    if (!t || !t.matches) return;
    if (t.matches('input[data-reveal]')) syncReveal(t);
    if (t.matches('input[type=radio],input[type=checkbox],select') && t.form) syncWhen(t.form);
  });

  document.addEventListener('click', function (e) {
    var b = e.target.closest ? e.target.closest('[data-tokenfield-remove]') : null;
    if (!b) return;
    var chip = b.closest('.tokenfield-chip');
    if (chip) {
      var host = chip.closest('[data-tokenfield]');
      chip.remove();
      if (host) host.dispatchEvent(new CustomEvent('tokenfield:change', { bubbles: true }));
    }
  });

  function init() {
    qsa(document, 'input[data-reveal]').forEach(syncReveal);
    qsa(document, 'form').forEach(function (f) {
      if (f.querySelector('[data-when-name]')) syncWhen(f);
    });
  }

  if (document.readyState === 'loading') document.addEventListener('DOMContentLoaded', init);
  else init();
})();
