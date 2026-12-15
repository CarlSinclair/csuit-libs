(function () {
  if (window.uiReauth || !window.fetch) return;
  var native = window.fetch.bind(window);
  var pending = null;
  var settle = null;

  function modal() { return document.getElementById('ui-reauth'); }

  function meta() { return document.querySelector('meta[name="csrf-token"]'); }

  function pathOf(input) {
    try {
      var url = typeof input === 'string' ? input : (input && input.url) || String(input);
      var u = new URL(url, location.href);
      return u.origin === location.origin ? u.pathname : null;
    } catch (e) { return null; }
  }

  var leaving = false;
  var logoutPath = /(^|\/)logout$/;

  function isLogout(path) { return path !== null && logoutPath.test(path); }

  function pathOfTarget(el) {
    var node = el && el.closest ? el.closest('a[href], form[action], button[formaction]') : null;
    if (!node) return null;
    var raw = node.getAttribute('href') || node.getAttribute('action') || node.getAttribute('formaction');
    return raw ? pathOf(raw) : null;
  }

  function skipped(input) {
    var m = modal();
    var p = pathOf(input);
    if (!m || p === null) return true;
    return p === m.getAttribute('data-action') || p === m.getAttribute('data-login');
  }

  function ended(res) {
    if (res.status === 401 && res.headers.get('X-Session-Ended') === '1') return true;
    var m = modal();
    if (!m || !res.redirected) return false;
    try {
      var u = new URL(res.url);
      return u.origin === location.origin && u.pathname === m.getAttribute('data-login');
    } catch (e) { return false; }
  }

  function show(key) {
    var m = modal();
    if (!m) return;
    var box = m.querySelector('[data-reauth-error]');
    if (key && box) {
      box.textContent = box.getAttribute('data-msg-' + key) || box.getAttribute('data-msg-default') || '';
      box.hidden = false;
    } else if (box) {
      box.hidden = true;
    }
  }

  function open() {
    var m = modal();
    if (!m) return;
    m.classList.add('js-open');
    var f = m.querySelector('input[name="password"]');
    if (f) f.focus();
  }

  function close() {
    var m = modal();
    if (m) m.classList.remove('js-open');
  }

  function need() {
    if (pending) return pending;
    pending = new Promise(function (resolve) { settle = resolve; });
    show('');
    open();
    return pending;
  }

  function done(csrf) {
    var tag = meta();
    if (csrf && tag) tag.setAttribute('content', csrf);
    close();
    var r = settle;
    pending = null;
    settle = null;
    if (r) r();
  }

  function post(form, retried) {
    var h = { 'X-Requested-With': 'XMLHttpRequest', 'Content-Type': 'application/x-www-form-urlencoded' };
    var tag = meta();
    var sent = tag && tag.content ? tag.content : '';
    if (sent) h['X-CSRF-Token'] = sent;
    var body = new URLSearchParams(new FormData(form)).toString();
    return native(modal().getAttribute('data-action'), { method: 'POST', credentials: 'same-origin', headers: h, body: body }).then(function (res) {
      var fresh = res.headers.get('X-CSRF-Token');
      if ((res.status === 403 || res.status === 419) && !retried && fresh && fresh !== sent) {
        if (tag) tag.setAttribute('content', fresh);
        return post(form, true);
      }
      return res.json().then(function (j) { return { ok: res.ok, j: j || {} }; }, function () { return { ok: false, j: {} }; });
    });
  }

  function submit(e) {
    var form = e.target.closest && e.target.closest('[data-reauth-form]');
    if (!form) return;
    e.preventDefault();
    e.stopPropagation();
    var btn = form.querySelector('button[type="submit"]');
    if (btn) btn.disabled = true;
    post(form, false).then(function (r) {
      if (btn) btn.disabled = false;
      if (r.ok && r.j.ok) { done(r.j.csrf || ''); return; }
      var key = r.j.error || 'default';
      show(key);
    }, function (err) {
      console.error('reauth request failed', err);
      if (btn) btn.disabled = false;
      show('network');
    });
  }

  document.addEventListener('submit', submit, true);

  function withToken(init) {
    var tag = meta();
    if (!tag || !tag.content) return init;
    var next = Object.assign({}, init || {});
    var h = new Headers(next.headers || {});
    if (h.has('X-CSRF-Token')) h.set('X-CSRF-Token', tag.content);
    next.headers = h;
    return next;
  }

  function markLeaving(e) {
    if (isLogout(pathOfTarget(e.target))) leaving = true;
  }

  document.addEventListener('click', markLeaving, true);
  document.addEventListener('submit', markLeaving, true);

  window.fetch = function (input, init) {
    if (isLogout(pathOf(input))) leaving = true;
    if (leaving || skipped(input)) return native(input, init);
    var spare = typeof Request !== 'undefined' && input instanceof Request ? input.clone() : null;
    return native(input, init).then(function (res) {
      if (!ended(res)) return res;
      return need().then(function () {
        return native(spare || input, withToken(init));
      });
    });
  };

  window.uiReauth = { open: need };
})();
