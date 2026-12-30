(function () {
  var body = document.body;

  function mobile() {
    return window.matchMedia && window.matchMedia('(max-width: 768px)').matches;
  }

  function store(key, value) {
    try {
      localStorage.setItem(key, value);
    } catch (err) {
      console.warn('uikit: could not save ' + key, err);
    }
  }

  function read(key) {
    try {
      return localStorage.getItem(key);
    } catch (err) {
      console.warn('uikit: could not read ' + key, err);
      return null;
    }
  }

  function initDark() {
    var toggle = document.getElementById('dswitch');
    if (!toggle || toggle.dataset.uiBound === '1') return;
    toggle.dataset.uiBound = '1';
    function apply(dark) {
      body.classList.toggle('dark-mode', dark);
      toggle.checked = dark;
      document.dispatchEvent(new CustomEvent('ui:theme', { detail: { dark: dark } }));
    }
    var saved = read('darkMode');
    if (saved !== null) apply(saved === 'true');
    else if (window.matchMedia && window.matchMedia('(prefers-color-scheme: light)').matches) apply(false);
    else toggle.checked = body.classList.contains('dark-mode');
    if (window.matchMedia) {
      window.matchMedia('(prefers-color-scheme: dark)').addEventListener('change', function (e) {
        if (read('darkMode') === null) apply(e.matches);
      });
    }
    toggle.addEventListener('change', function () {
      store('darkMode', toggle.checked ? 'true' : 'false');
      apply(toggle.checked);
    });
  }

  function groupKey(group) {
    var label = group.querySelector('[data-sidebar-group-toggle] span');
    return 'sidebar_group:' + (label ? label.textContent.trim() : '');
  }

  function initGroups(root) {
    (root || document).querySelectorAll('details.sidebar-group').forEach(function (group) {
      if (read(groupKey(group)) === '0') group.removeAttribute('open');
    });
  }

  document.addEventListener('toggle', function (e) {
    var group = e.target;
    if (group && group.classList && group.classList.contains('sidebar-group')) {
      store(groupKey(group), group.open ? '1' : '0');
    }
  }, true);

  window.ui = window.ui || {};
  window.ui.initGroups = initGroups;
  window.ui.initShell = function () { initDark(); initGroups(); };

  document.addEventListener('click', function (e) {
    var back = e.target.closest && e.target.closest('.modal a[href="#"]');
    if (!back) return;
    var m = back.closest('.modal');
    if (!m || !(m.classList.contains('open') || m.classList.contains('js-open'))) return;
    e.preventDefault();
    e.stopPropagation();
    m.classList.remove('js-open', 'open');
    if (location.hash) history.replaceState(null, '', location.pathname + location.search);
  }, true);

  document.addEventListener('click', function (e) {
    var t = e.target;
    var nav = t.closest('[data-admin-sidebar-toggle]');
    if (nav) {
      e.preventDefault();
      var cls = mobile() ? 'admin-sidebar-open' : 'admin-sidebar-collapsed';
      body.classList.toggle(cls);
      var on = body.classList.contains(cls);
      nav.setAttribute('aria-expanded', mobile() ? String(on) : String(!on));
      return;
    }
    if (mobile() && body.classList.contains('admin-sidebar-open')) {
      if (!t.closest('.admin-sidebar')) body.classList.remove('admin-sidebar-open');
      else if (t.closest('.sidebar-group-links a[href]')) body.classList.remove('admin-sidebar-open');
    }
    if (!t.closest('.account-dropdown')) {
      document.querySelectorAll('.account-dropdown[open]').forEach(function (d) {
        d.removeAttribute('open');
      });
    }
  });

  function boot() {
    initDark();
    initGroups();
  }
  if (document.readyState === 'loading') document.addEventListener('DOMContentLoaded', boot);
  else boot();
})();

(function () {
  var ICONS = { success: '✓', error: '✕', warning: '⚠', info: 'ℹ' };

  function container() {
    var c = document.getElementById('flash-messages-container');
    if (!c) {
      c = document.createElement('div');
      c.id = 'flash-messages-container';
      c.className = 'flash-messages-container';
      document.body.appendChild(c);
    }
    return c;
  }

  function remove(el) {
    el.classList.add('removing');
    setTimeout(function () { el.remove(); }, 300);
  }

  function text(tag, cls, value) {
    var n = document.createElement(tag);
    n.className = cls;
    n.textContent = value;
    return n;
  }

  window.showFlash = function (type, title, message, duration) {
    var kind = ICONS[type] ? type : 'info';
    var ms = duration || (kind === 'error' ? 6000 : 4000);
    var el = document.createElement('div');
    el.className = 'flash-message ' + kind;
    el.setAttribute('role', kind === 'error' ? 'alert' : 'status');
    el.appendChild(text('div', 'flash-icon', ICONS[kind]));
    var body = document.createElement('div');
    body.className = 'flash-content';
    if (title) body.appendChild(text('div', 'flash-title', title));
    if (message) body.appendChild(text('div', 'flash-message-text', message));
    el.appendChild(body);
    var close = document.createElement('button');
    close.type = 'button';
    close.className = 'flash-close';
    close.innerHTML = '&times;';
    close.addEventListener('click', function () { remove(el); });
    el.appendChild(close);
    container().appendChild(el);
    if (ms > 0) setTimeout(function () { remove(el); }, ms);
    return el;
  };

  window.successFlash = function (title, message) { return window.showFlash('success', title, message); };
  window.errorFlash = function (title, message) { return window.showFlash('error', title, message); };
  window.warningFlash = function (title, message) { return window.showFlash('warning', title, message); };
  window.infoFlash = function (title, message) { return window.showFlash('info', title, message); };

  window.clearFlashes = function () {
    var c = document.getElementById('flash-messages-container');
    if (c) c.innerHTML = '';
  };

  window.handleAjaxFlash = function (response) {
    var f = response && response.flash;
    if (f && f.type && (f.title || f.message)) window.showFlash(f.type, f.title, f.message || '', f.duration);
  };

  function flashFrom(el) {
    var value = ((el.content ? el.content.textContent : el.textContent) || '').trim();
    if (!value) return null;
    return { type: el.getAttribute('data-type') || 'info', title: value, duration: parseInt(el.getAttribute('data-duration'), 10) || 0 };
  }

  window.showFlashTemplates = function (root) {
    (root || document).querySelectorAll('template[data-flash-toast]').forEach(function (el) {
      var f = flashFrom(el);
      el.remove();
      if (f) window.showFlash(f.type, f.title, '', f.duration);
    });
  };

  window.ui = window.ui || {};
  window.ui.flashOf = function (doc) {
    var el = doc && doc.querySelector('template[data-flash-toast]');
    return el ? flashFrom(el) : null;
  };

  function boot() {
    window.showFlashTemplates(document);
  }
  if (document.readyState === 'loading') document.addEventListener('DOMContentLoaded', boot);
  else boot();
})();

(function () {
  window.ui = window.ui || {};

  function keyOf(el) {
    return el.getAttribute('data-sync') || el.id || '';
  }

  function counterpart(doc, el) {
    var key = keyOf(el);
    if (!key) return null;
    var byAttr = doc.querySelector('[data-sync="' + key.replace(/"/g, '\\"') + '"]');
    if (byAttr) return byAttr;
    return el.id ? doc.getElementById(el.id) : null;
  }

  window.ui.swapRegions = function (doc) {
    Array.prototype.slice.call(document.querySelectorAll('[data-sync]')).forEach(function (el) {
      var next = counterpart(doc, el);
      if (!next) return;
      var open = Array.prototype.map.call(el.querySelectorAll('details'), function (d) { return d.open; });
      var kept = el.querySelector('[data-keep-live]');
      var fresh = document.adoptNode(next.cloneNode(true));
      el.replaceWith(fresh);
      Array.prototype.forEach.call(fresh.querySelectorAll('details'), function (d, i) {
        if (i < open.length) d.open = open[i];
      });
      if (kept) {
        var slot = fresh.querySelector('[data-keep-live]');
        if (slot) slot.replaceWith(kept);
      }
    });
  };

  window.ui.ran = window.ui.ran || {};

  window.ui.noteRan = function () {
    Array.prototype.forEach.call(document.querySelectorAll('script[src]'), function (s) {
      var src = s.getAttribute('src');
      window.ui.ran[src.split('?')[0]] = src;
    });
  };

  function loadScript(src, rerun) {
    return new Promise(function (resolve) {
      var s = document.createElement('script');
      s.src = src;
      s.async = false;
      s.setAttribute('data-ajax-src', src);
      window.ui.ran[src.split('?')[0]] = src;
      s.onload = function () { resolve(); };
      s.onerror = function () { console.error('uikit: page script failed', src); resolve(); };
      document.body.appendChild(s);
    });
  }

  window.ui.syncAssets = function (doc) {
    Array.prototype.forEach.call(doc.querySelectorAll('link[rel="stylesheet"][href]'), function (l) {
      var href = l.getAttribute('href');
      if (document.querySelector('link[data-ajax-href="' + href + '"], link[href="' + href + '"]')) return;
      var link = document.createElement('link');
      link.rel = 'stylesheet';
      link.href = href;
      link.setAttribute('data-ajax-href', href);
      document.head.appendChild(link);
    });
    var chain = Promise.resolve();
    Array.prototype.forEach.call(doc.__ajaxScripts || doc.querySelectorAll('script[src]'), function (s) {
      var src = s.getAttribute('src');
      var existing = document.querySelector('script[data-ajax-src="' + src + '"], script[src="' + src + '"]');
      var ran = window.ui.ran[src.split('?')[0]] === src;
      var rerun = s.hasAttribute('data-rerun');
      if ((existing || ran) && !rerun) return;
      chain = chain.then(function () { return existing ? window.ui.reloadScript(src) : loadScript(src, rerun); });
    });
    return chain;
  };

  window.ui.pageEvent = function (url, partial) {
    document.dispatchEvent(new CustomEvent('ui:page', { detail: { url: url || location.href, partial: !!partial } }));
  };

  window.ui.csrfHeaders = function () {
    var meta = document.querySelector('meta[name="csrf-token"]');
    return meta && meta.content ? { 'X-CSRF-Token': meta.content } : {};
  };

  window.ui.applyFetched = function (html, beforeEvent) {
    var doc = new DOMParser().parseFromString(html, 'text/html');
    window.ui.swapRegions(doc);
    if (typeof beforeEvent === 'function') beforeEvent(doc);
    window.ui.pageEvent(location.href, true);
    return doc;
  };

  window.ui.refreshInner = function (selectors) {
    return fetch(location.href, {
      credentials: 'same-origin',
      headers: { 'X-Requested-With': 'XMLHttpRequest', 'Accept': 'text/html' }
    }).then(function (resp) {
      if (!resp.ok) throw new Error('status ' + resp.status);
      return resp.text();
    }).then(function (html) {
      var doc = new DOMParser().parseFromString(html, 'text/html');
      selectors.forEach(function (sel) {
        var next = doc.querySelector(sel);
        var current = document.querySelector(sel);
        if (next && current) current.innerHTML = next.innerHTML;
        else console.error('ui.refreshInner: region missing selector=' + sel);
      });
      return doc;
    });
  };

  window.ui.refresh = function (beforeEvent) {
    return fetch(location.href, {
      credentials: 'same-origin',
      headers: Object.assign({ 'X-Requested-With': 'XMLHttpRequest' }, window.ui.csrfHeaders())
    }).then(function (resp) {
      if (!resp.ok) throw new Error('status ' + resp.status);
      return resp.text();
    }).then(function (html) {
      var doc = window.ui.applyFetched(html, beforeEvent);
      window.showFlashTemplates(doc);
      return doc;
    });
  };
})();

(function () {
  "use strict";
  window.ui = window.ui || {};

  var tracked = {};
  var rerunPaths = {};
  var activePath = "";
  var nativeDocAdd = document.addEventListener;
  var nativeWinAdd = window.addEventListener;

  function pathOf(src) { return String(src || "").split("?")[0]; }

  function currentPath() {
    var cs = document.currentScript;
    if (cs && cs.getAttribute("src")) return pathOf(cs.getAttribute("src"));
    return activePath;
  }

  function wrapAdd(target, native) {
    return function (type, fn, opts) {
      var path = currentPath();
      if (!path || typeof fn !== "function") return native.call(this, type, fn, opts);
      var use = fn;
      if (target === document && type === "DOMContentLoaded") {
        use = function (e) {
          var prev = activePath;
          activePath = path;
          try { return fn.call(this, e); } finally { activePath = prev; }
        };
        if (document.readyState !== "loading" && rerunPaths[path]) {
          window.setTimeout(function () { use.call(document, new Event("DOMContentLoaded")); }, 0);
          return;
        }
      }
      (tracked[path] = tracked[path] || []).push({ target: target, type: type, fn: use, opts: opts });
      return native.call(this, type, use, opts);
    };
  }

  document.addEventListener = wrapAdd(document, nativeDocAdd);
  window.addEventListener = wrapAdd(window, nativeWinAdd);

  window.ui.reloadScript = function (src) {
    var path = pathOf(src);
    rerunPaths[path] = true;
    (tracked[path] || []).forEach(function (t) { t.target.removeEventListener(t.type, t.fn, t.opts); });
    tracked[path] = [];
    Array.prototype.forEach.call(document.querySelectorAll("script[src]"), function (s) {
      if (pathOf(s.getAttribute("src")) === path && s.parentNode) s.parentNode.removeChild(s);
    });
    return new Promise(function (resolve) {
      var s = document.createElement("script");
      s.src = src;
      s.async = false;
      s.setAttribute("data-ajax-src", src);
      s.addEventListener("load", resolve);
      s.addEventListener("error", function () { console.error("uikit: page script failed", { src: src }); resolve(); });
      document.body.appendChild(s);
    });
  };
})();

(function () {
  'use strict';

  var root = document.documentElement;
  root.classList.add('js');

  function on() {
    return !!document.body && document.body.hasAttribute('data-ajax');
  }

  var current = null;
  var pollTimer = 0;
  var debounce = 0;
  var lastKey = location.pathname + location.search;

  function same(url) {
    try {
      var u = new URL(url, location.href);
      if (u.origin !== location.origin) return false;
      if (document.body.getAttribute('data-ajax-scope') === 'sidebar' && !document.querySelector('.admin-sidebar')) return false;
      var skip = (document.body.getAttribute('data-ajax-skip') || '').split(',');
      for (var i = 0; i < skip.length; i++) {
        var rule = skip[i].trim();
        if (!rule) continue;
        if (rule.charAt(rule.length - 1) === '$') { if (u.pathname === rule.slice(0, -1)) return false; continue; }
        if (rule.charAt(0) === '*' ? u.pathname.slice(-(rule.length - 1)) === rule.slice(1) : u.pathname.indexOf(rule) === 0) return false;
      }
      return true;
    } catch (e) { return false; }
  }

  function notify(text) {
    if (!text) return;
    if (window.showFlash) window.showFlash('error', text, '');
  }

  function fallbackErr() {
    return document.body.getAttribute('data-err') || '';
  }

  function stopPoll() {
    if (pollTimer) { clearTimeout(pollTimer); pollTimer = 0; }
  }

  function schedulePoll() {
    stopPoll();
    var m = document.querySelector('main[data-poll]');
    if (!m) return;
    var secs = parseInt(m.getAttribute('data-poll'), 10);
    if (!secs || secs < 1) return;
    pollTimer = setTimeout(function () {
      load(location.href, { poll: true, history: 'none' });
    }, secs * 1000);
  }

  function swapSidebar(doc) {
    var from = doc.getElementById('admin-sidebar');
    var to = document.getElementById('admin-sidebar');
    if (!from || !to || from.innerHTML === to.innerHTML) return;
    var open = Array.prototype.map.call(to.querySelectorAll('details'), function (d) { return d.open; });
    to.innerHTML = from.innerHTML;
    Array.prototype.forEach.call(to.querySelectorAll('details'), function (d, i) {
      if (i < open.length) d.open = open[i];
    });
  }

  function captureFocus(scope) {
    var a = document.activeElement;
    if (!a || a === document.body || !scope.contains(a) || !a.matches('input, textarea, select')) return null;
    return {
      id: a.id || '',
      name: a.getAttribute('name') || '',
      start: typeof a.selectionStart === 'number' ? a.selectionStart : null,
      end: typeof a.selectionEnd === 'number' ? a.selectionEnd : null
    };
  }

  function restoreFocus(scope, f) {
    if (!f || (!f.id && !f.name)) return;
    var sel = f.id ? '#' + CSS.escape(f.id) : '[name="' + CSS.escape(f.name) + '"]';
    var el = scope.querySelector(sel);
    if (!el) return;
    el.focus({ preventScroll: true });
    if (el.setSelectionRange && f.start !== null) {
      var len = el.value.length;
      try { el.setSelectionRange(Math.min(f.start, len), Math.min(f.end === null ? len : f.end, len)); } catch (e) { return; }
    }
  }

  function staleAssets(doc) {
    var scripts = document.querySelectorAll('script[src]');
    var live = {};
    Array.prototype.forEach.call(scripts, function (s) {
      var src = s.getAttribute('src');
      live[src.split('?')[0]] = src;
    });
    return Array.prototype.some.call(doc.querySelectorAll('script[src]'), function (s) {
      var src = s.getAttribute('src');
      var have = live[src.split('?')[0]] || window.ui.ran[src.split('?')[0]];
      return !!have && have !== src && !s.hasAttribute('data-rerun');
    });
  }

  function swap(doc, o) {
    var sel = o.target || 'main';
    window.ui.noteRan();
    if (staleAssets(doc)) return false;
    if (!o.target && !!doc.querySelector('.admin-sidebar') !== !!document.querySelector('.admin-sidebar')) return false;
    var from = doc.querySelector(sel);
    var to = document.querySelector(sel);
    if (!from || !to) return false;
    var focus = captureFocus(to);
    doc.__ajaxScripts = Array.prototype.slice.call(doc.querySelectorAll('script[src]'));
    Array.prototype.forEach.call(from.querySelectorAll('script[src]'), function (s) { s.parentNode.removeChild(s); });
    var adopted = document.adoptNode(from);
    to.replaceWith(adopted);
    window.ui.swapRegions(doc);
    swapSidebar(doc);
    if (doc.title) document.title = doc.title;
    var lang = doc.documentElement.getAttribute('lang');
    if (lang) root.setAttribute('lang', lang);
    document.body.classList.remove('admin-sidebar-open');
    restoreFocus(adopted, focus);
    window.showFlashTemplates(doc);
    window.showFlashTemplates(adopted);
    return true;
  }

  function closeTargets(keepId) {
    document.querySelectorAll('.modal.js-open:not([data-keep-open])').forEach(function (m) { if (m.id !== keepId) m.classList.remove('js-open'); });
    var u = new URL(location.href);
    if (u.searchParams.has('open')) {
      u.searchParams.delete('open');
      history.replaceState(history.state, '', u.pathname + u.search);
    }
  }

  function depth() {
    var st = history.state;
    return st && typeof st.depth === 'number' ? st.depth : 0;
  }

  window.ui.historyDepth = depth;

  if (on() && (!history.state || typeof history.state.depth !== 'number')) {
    try { history.replaceState({ ui: true, depth: 0 }, '', location.href); } catch (e) { console.error('ajax history seed failed', e); }
  }

  var prefetched = {};

  function prefetch(url) {
    var hit = prefetched[url];
    if (hit && Date.now() - hit.at < 8000) return;
    var p = fetch(url, { credentials: 'same-origin', headers: { 'X-Requested-With': 'XMLHttpRequest' } });
    p.catch(function (err) {
      console.error('ajax prefetch failed url=' + url, err);
      delete prefetched[url];
    });
    prefetched[url] = { promise: p, at: Date.now() };
  }

  function takePrefetched(url) {
    var hit = prefetched[url];
    delete prefetched[url];
    return hit && Date.now() - hit.at < 8000 ? hit.promise : null;
  }

  function onIntent(e) {
    if (!on()) return;
    var a = e.target && e.target.closest ? e.target.closest('.admin-sidebar a[href]') : null;
    if (!a || a.getAttribute('href').charAt(0) === '#' || !same(a.href) || a.target) return;
    var u = new URL(a.href, location.href);
    if (u.pathname === location.pathname && u.search === location.search) return;
    prefetch(u.href);
  }

  document.addEventListener('mouseover', onIntent, true);
  document.addEventListener('pointerdown', onIntent, true);

  function csrfRetry(res, sent) {
    if (res.status !== 403 && res.status !== 419) return false;
    var fresh = res.headers.get('X-CSRF-Token');
    if (!fresh || fresh === sent) return false;
    var meta = document.querySelector('meta[name="csrf-token"]');
    if (meta) meta.setAttribute('content', fresh);
    return true;
  }

  function load(url, o) {
    o = o || {};
    if (current) current.abort();
    var ctl = new AbortController();
    current = ctl;
    stopPoll();
    if (!o.poll) root.classList.add('ui-loading');
    var init = { credentials: 'same-origin', headers: Object.assign({ 'X-Requested-With': 'XMLHttpRequest' }, window.ui.csrfHeaders()), signal: ctl.signal };
    if (o.body) {
      init.method = 'POST';
      init.body = o.body;
      if (typeof o.body === 'string') init.headers['Content-Type'] = 'application/x-www-form-urlencoded';
    }
    var pre = !o.body && !o.poll ? takePrefetched(new URL(url, location.href).href) : null;
    return (pre || fetch(url, init)).then(function (res) {
      if (o.body && !o.csrfRetried && csrfRetry(res, init.headers['X-CSRF-Token'])) {
        return load(url, Object.assign({}, o, { csrfRetried: true }));
      }
      if (res.headers.get('X-UI-Reload')) { location.assign(res.url); return null; }
      if (res.redirected && !same(res.url)) { location.assign(res.url); return null; }
      var ct = res.headers.get('Content-Type') || '';
      if (ct.indexOf('application/json') >= 0) {
        return res.json().then(function (data) {
          var f = data && data.flash;
          var msg = data && (data.error || (f && (f.message || f.title)) || data.message);
          if (!res.ok || (data && data.error)) {
            notify(msg || fallbackErr());
            schedulePoll();
            return null;
          }
          if (window.handleAjaxFlash) window.handleAjaxFlash(data);
          return load(location.href, { history: 'none', keepScroll: true });
        });
      }
      if (ct.indexOf('text/html') < 0) {
        if (!res.ok && ct.indexOf('text/plain') >= 0) {
          return res.text().then(function (t) {
            var line = (t || '').trim();
            notify(line && line.length <= 200 && line.indexOf('\n') < 0 ? line : fallbackErr());
            schedulePoll();
            return null;
          });
        }
        if (!res.ok) { notify(fallbackErr()); schedulePoll(); return null; }
        location.assign(res.url);
        return null;
      }
      return res.text().then(function (text) {
        var doc = new DOMParser().parseFromString(text, 'text/html');
        if (!swap(doc, o)) { location.assign(res.url); return; }
        window.ui.syncAssets(doc);
        if (o.ok && window.showFlash) window.showFlash('success', o.ok, '');
        var finalURL = withHash(res.url, url, o);
        if (o.history !== 'none' && same(finalURL)) {
          var keep = o.body && !res.redirected;
          if (!keep) {
            if (o.history === 'replace') history.replaceState({ ui: true, depth: depth() }, '', finalURL);
            else history.pushState({ ui: true, depth: depth() + 1 }, '', finalURL);
          }
        } else if (res.redirected && same(finalURL) && finalURL !== location.href) {
          history.replaceState(null, '', finalURL);
        }
        if (!o.target && o.history !== 'none' && !o.keepScroll) window.scrollTo(0, 0);
        document.querySelectorAll('details.account-dropdown[open]').forEach(function (d) { d.removeAttribute('open'); });
        lastKey = location.pathname + location.search;
        window.ui.pageEvent(finalURL, !!o.target);
        schedulePoll();
      });
    }).then(function (v) {
      if (current === ctl) root.classList.remove('ui-loading');
      return v;
    }, function (e) {
      if (current === ctl) root.classList.remove('ui-loading');
      throw e;
    }).catch(function (e) {
      if (e && e.name === 'AbortError') return;
      console.error('ajax request failed url=' + url, e);
      notify(fallbackErr());
      schedulePoll();
    });
  }

  function withHash(got, asked, o) {
    var to = new URL(got, location.href);
    var from = new URL(asked, location.href);
    if (!to.hash && from.hash && (o.history !== 'none' || o.back) && to.origin === from.origin && to.pathname === from.pathname) to.hash = from.hash;
    return to.href;
  }

  window.ui = window.ui || {};
  window.ui.load = load;
  window.ui.reload = function () { return load(location.href, { history: 'none', keepScroll: true }); };

  function submitSwap(form, submitter) {
    var action = form.getAttribute('action') || location.pathname + location.search;
    var url = new URL(action, location.href);
    var body = new FormData(form);
    if (submitter && submitter.name) body.append(submitter.name, submitter.value);
    var buttons = Array.prototype.slice.call(form.querySelectorAll('button[type="submit"], input[type="submit"]'));
    buttons.forEach(function (b) { b.disabled = true; });
    var errorText = form.getAttribute('data-swap-error') || fallbackErr();
    var okText = form.getAttribute('data-swap-ok') || '';
    function fail(detail, text) {
      console.error('swap form failed action=' + url.toString(), detail);
      notify(text || errorText);
    }
    var headers = Object.assign({
      'X-Requested-With': 'XMLHttpRequest',
      'X-UI-Swap': '1',
      'X-UI-Return': location.pathname + location.search
    }, window.ui.csrfHeaders());
    function send(retried) {
      var h = Object.assign({}, headers, window.ui.csrfHeaders());
      return fetch(url.toString(), {
        method: (form.getAttribute('method') || 'POST').toUpperCase(),
        body: body,
        credentials: 'same-origin',
        headers: h,
        redirect: 'manual'
      }).then(function (res) {
        if (!retried && csrfRetry(res, h['X-CSRF-Token'])) return send(true);
        return res;
      });
    }
    var formModal = form.closest('.modal');
    function closeFormModal() { if (formModal) formModal.classList.remove('js-open'); }
    return send(false).then(function (res) {
      var ext = res.headers.get('X-UI-External');
      if (ext) { location.assign(ext); return null; }
      var loc = res.headers.get('X-UI-Location');
      if (loc) {
        var dest = new URL(loc, location.href);
        var here = dest.pathname === location.pathname && dest.search === location.search;
        var shown = res.headers.get('X-UI-Json') === '1' ? okText : '';
        closeFormModal();
        if (form.hasAttribute('data-swap-public') && (!same(dest.href) || !here || !document.querySelector('main'))) {
          location.assign(dest.href);
          return null;
        }
        return load(dest.href, { history: here ? 'replace' : 'push', ok: shown, keepScroll: here });
      }
      if (res.type === 'opaqueredirect') { location.reload(); return null; }
      var ct = res.headers.get('Content-Type') || '';
      if (ct.indexOf('application/json') >= 0) {
        return res.json().then(function (data) {
          var f = data && data.flash;
          var msg = data && (data.error || (f && (f.message || f.title)) || data.message);
          if (!res.ok || (data && (data.error || data.ok === false))) { fail({ status: res.status, data: data }, msg); return null; }
          closeFormModal();
          return load(location.href, { history: 'none', keepScroll: true, ok: okText });
        });
      }
      if (ct.indexOf('text/html') >= 0) {
        return res.text().then(function (text) {
          var doc = new DOMParser().parseFromString(text, 'text/html');
          if (!swap(doc, { history: 'none', keepScroll: true })) { document.open(); document.write(text); document.close(); return null; }
          if (res.ok) closeFormModal();
          window.ui.syncAssets(doc);
          if (res.ok && okText && window.showFlash) window.showFlash('success', okText, '');
          lastKey = location.pathname + location.search;
          window.ui.pageEvent(location.href, false);
          return null;
        });
      }
      fail({ status: res.status, type: ct });
      return null;
    }).catch(function (err) {
      fail(String(err));
    }).then(function () {
      buttons.forEach(function (b) { if (b.isConnected) b.disabled = false; });
    });
  }

  window.ui.submitSwap = submitSwap;

  document.addEventListener('click', function (e) {
    if (!on()) return;
    var a = e.target.closest('a[href]');
    if (a && a.getAttribute('href').charAt(0) === '#') { closeTargets(a.getAttribute('href').slice(1)); return; }
    if (!a || e.defaultPrevented || e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return;
    if (a.target || a.hasAttribute('download') || a.hasAttribute('data-back-link') || a.getAttribute('data-ajax') === 'off' || !same(a.href)) return;
    var dest = new URL(a.href, location.href);
    if (a.closest('.pagination')) {
      new URL(location.href).searchParams.forEach(function (v, k) {
        if (k !== 'page' && !dest.searchParams.has(k)) dest.searchParams.set(k, v);
      });
    }
    e.preventDefault();
    load(dest.href, { target: a.getAttribute('data-target') || '', history: 'push' });
  });

  window.addEventListener('submit', function (e) {
    if (!on()) return;
    var form = e.target;
    if (!(form instanceof HTMLFormElement) || e.defaultPrevented || form.getAttribute('data-ajax') === 'off') return;
    if (form.hasAttribute('data-swap')) {
      e.preventDefault();
      submitSwap(form, e.submitter || null);
      return;
    }
    if (document.body.getAttribute('data-ajax-forms') === 'optin') return;
    var sub = e.submitter || null;
    var rawAction = form.getAttribute('action');
    var subAction = sub && sub.getAttribute('formaction');
    var action = subAction ? new URL(subAction, location.href).href : (rawAction ? new URL(rawAction, location.href).href : location.href);
    if (!same(action)) return;
    var method = ((sub && sub.getAttribute('formmethod')) || form.method || 'get').toLowerCase();
    var fd = new FormData(form, sub);
    var data = new URLSearchParams(fd);
    var auto = form.hasAttribute('data-auto');
    var target = form.getAttribute('data-target') || '';
    var multipart = (form.getAttribute('enctype') || '').toLowerCase() === 'multipart/form-data';
    e.preventDefault();
    if (method === 'post') {
      var buttons = Array.prototype.slice.call(form.querySelectorAll('button[type="submit"], input[type="submit"]'));
      buttons.forEach(function (b) { b.disabled = true; });
      var done = load(action, { body: multipart ? fd : data.toString(), target: target, history: 'push' });
      var release = function () { buttons.forEach(function (b) { if (b.isConnected) b.disabled = false; }); };
      done.then(release, release);
      return;
    }
    var u = new URL(action, location.href);
    u.search = data.toString();
    load(u.href, { target: target, history: auto ? 'replace' : 'push', keepScroll: !!target });
  });

  document.addEventListener('input', function (e) {
    if (!on()) return;
    var form = e.target.closest('form[data-auto]');
    if (!form) return;
    var t = e.target;
    if (t.tagName === 'SELECT' || t.type === 'checkbox' || t.type === 'date' || t.type === 'file') return;
    clearTimeout(debounce);
    debounce = setTimeout(function () { form.requestSubmit(); }, 350);
  });

  document.addEventListener('change', function (e) {
    if (!on()) return;
    var t = e.target;
    var form = t.closest('form[data-auto]');
    if (form && (t.tagName === 'SELECT' || t.type === 'checkbox' || t.type === 'date' || (t.type === 'file' && t.files.length))) {
      clearTimeout(debounce);
      form.requestSubmit();
    }
  });

  window.addEventListener('popstate', function () {
    if (!on()) return;
    if (location.pathname + location.search === lastKey) return;
    load(location.href, { history: 'none', back: true });
  });

  function init() {
    if (!on()) return;
    window.ui.pageEvent(location.href, false);
    schedulePoll();
  }

  if (document.readyState === 'loading') document.addEventListener('DOMContentLoaded', init);
  else init();
}());

(function () {
  "use strict";


  function copy(btn) {
    var src = document.getElementById(btn.getAttribute("data-copy-from"));
    if (!src) return;
    var text = src.value;
    var done = function () {
      btn.setAttribute("title", (btn.closest("[data-copied]") || btn).getAttribute("data-copied") || btn.getAttribute("title") || "");
      btn.classList.add("copied");
      setTimeout(function () { btn.classList.remove("copied"); }, 1500);
    };
    if (navigator.clipboard && navigator.clipboard.writeText) {
      navigator.clipboard.writeText(text).then(done, function (e) { console.error("copy failed", e); src.select(); });
      return;
    }
    src.select();
    try { if (document.execCommand("copy")) done(); } catch (e) { console.error("copy failed", e); }
  }
  document.addEventListener("click", function (e) {
    var btn = e.target.closest && e.target.closest("[data-copy-from]");
    if (btn) copy(btn);
  });
})();

(function () {
  "use strict";
  var HOLD = 450, SLOP = 10;
  var timer = null, from = null, held = false;

  function boxOf(target) {
    var row = target.closest && target.closest("[data-pick-rows] tr");
    return row ? row.querySelector("[data-pick-box]") : null;
  }

  function boxes(list) { return Array.prototype.slice.call(list.querySelectorAll("[data-pick-box]")); }

  function picking(box) { return boxes(box.closest("[data-pick-rows]")).some(function (b) { return b.checked; }); }

  function sync(list) {
    var bar = list.querySelector("[data-pick-bar]");
    var any = boxes(list).some(function (b) { return b.checked; });
    list.classList.toggle("is-picking", any);
    if (bar) bar.classList.toggle("hidden", !any);
  }

  function put(box, on) {
    if (box.checked === on) return;
    box.checked = on;
    box.dispatchEvent(new Event("change", { bubbles: true }));
  }

  function drop() { clearTimeout(timer); timer = null; from = null; }

  function syncAll() { document.querySelectorAll("[data-pick-rows]").forEach(sync); }

  document.addEventListener("pointerdown", function (e) {
    drop();
    held = false;
    var box = e.button === 0 ? boxOf(e.target) : null;
    if (!box || picking(box) || e.target.closest("button, input, select, textarea, label")) return;
    from = { x: e.clientX, y: e.clientY };
    timer = setTimeout(function () {
      drop();
      held = true;
      put(box, true);
    }, HOLD);
  });
  document.addEventListener("pointermove", function (e) {
    if (from && Math.hypot(e.clientX - from.x, e.clientY - from.y) > SLOP) drop();
  });
  document.addEventListener("pointerup", drop);
  document.addEventListener("pointercancel", drop);
  document.addEventListener("dragstart", function (e) { if (boxOf(e.target)) e.preventDefault(); });
  document.addEventListener("contextmenu", function (e) {
    if (boxOf(e.target) && (held || timer)) e.preventDefault();
  });
  window.addEventListener("click", function (e) {
    var all = e.target.closest && e.target.closest("[data-pick-all]");
    if (all) {
      var every = boxes(all.closest("[data-pick-rows]"));
      var on = every.some(function (b) { return !b.checked; });
      every.forEach(function (b) { put(b, on); });
      return;
    }
    var box = boxOf(e.target);
    if (!box || e.target === box) return;
    if (!held && !picking(box)) return;
    e.preventDefault();
    e.stopPropagation();
    if (!held) put(box, !box.checked);
    held = false;
  }, true);
  document.addEventListener("change", function (e) {
    if (e.target.matches && e.target.matches("[data-pick-box]")) sync(e.target.closest("[data-pick-rows]"));
  });
  document.addEventListener("DOMContentLoaded", syncAll);
  document.addEventListener("ui:page", syncAll);
  window.addEventListener("pageshow", syncAll);
})();
