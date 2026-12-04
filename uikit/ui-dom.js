(function () {
  'use strict';

  var SVGNS = 'http://www.w3.org/2000/svg';
  var ICONS = '/static/ui/ui-icons.svg';

  function el(tag, cls, attrs, kids) {
    var n = document.createElement(tag);
    if (cls) n.className = cls;
    Object.keys(attrs || {}).forEach(function (k) {
      if (attrs[k] === undefined || attrs[k] === null || attrs[k] === false) return;
      if (k === 'text') n.textContent = attrs[k];
      else n.setAttribute(k, attrs[k] === true ? '' : attrs[k]);
    });
    (kids || []).forEach(function (c) { if (c) n.append(c); });
    return n;
  }

  function icon(name, cls, base) {
    var s = document.createElementNS(SVGNS, 'svg');
    s.setAttribute('class', 'icon ' + (cls || ''));
    s.setAttribute('aria-hidden', 'true');
    var u = document.createElementNS(SVGNS, 'use');
    u.setAttribute('href', (base || ICONS) + '#fa-' + name);
    s.append(u);
    return s;
  }

  function dswitch(label, base) {
    var wrap = el('div', '', { id: 'dark-switch' });
    var input = el('input', 'dswitch', { type: 'checkbox', id: 'dswitch' });
    var lab = el('label', 'dswitch-label', { for: 'dswitch', 'aria-label': label });
    var moon = icon('moon', 'fa fa-moon', base);
    var sun = icon('sun', 'fa fa-sun', base);
    lab.append(moon, sun, el('div', 'ball'));
    wrap.append(input, lab);
    return wrap;
  }

  function account(o, base) {
    var det = el('details', 'account-dropdown');
    var sum = el('summary', 'btn btn-sm btn-secondary btn-rounded account-dropdown-button', { 'aria-label': o.label || o.name });
    sum.append(icon('user', 'icon-white mr-5', base), el('span', 'account-name', { text: o.name }), icon('chevron-down', 'icon-white account-caret', base));
    var menu = el('div', 'account-dropdown-menu');
    (o.items || []).forEach(function (it) {
      if (it.divider) { menu.append(el('div', 'account-dropdown-divider')); return; }
      var a = el(it.href ? 'a' : 'button', 'account-dropdown-item', it.href ? { href: it.href } : { type: 'button' });
      a.append(icon(it.icon || 'gear', '', base), document.createTextNode(it.label));
      if (it.onClick) a.addEventListener('click', function (e) { e.preventDefault(); det.open = false; it.onClick(); });
      menu.append(a);
    });
    det.append(sum, menu);
    return det;
  }

  function topbar(o) {
    var base = o.icons || ICONS;
    var frag = document.createDocumentFragment();
    if (o.hasSidebar) {
      var tg = el('button', 'admin-topbar-nav-toggle', { type: 'button', 'data-admin-sidebar-toggle': true, 'aria-controls': 'admin-sidebar', 'aria-expanded': 'true', 'aria-label': o.menuLabel, title: o.menuLabel });
      tg.append(icon('menu', 'icon-white icon-20', base));
      frag.append(tg);
    }
    var corner = el('div', 'fixed-top-corner fixed-auth-area');
    (o.extra || []).forEach(function (n) { if (n) corner.append(n); });
    corner.append(dswitch(o.themeLabel, base));
    if (o.account) corner.append(account(o.account, base));
    frag.append(corner);
    return frag;
  }

  function sidebar(o) {
    var base = o.icons || ICONS;
    var aside = el('aside', 'admin-sidebar admin-shell-offset', { id: 'admin-sidebar' });
    var head = el('div', 'sidebar-header');
    var link = el('a', 'no-underline', { href: o.home });
    if (o.logo) link.append(el('img', 'sidebar-logo', { src: o.logo, alt: o.name }));
    link.append(el('h2', '', { text: o.name }));
    head.append(link);
    var nav = el('nav', 'sidebar-nav-shell');
    (o.groups || []).forEach(function (g) {
      if (!g.items || !g.items.length) return;
      var links = el('div', 'sidebar-group-links');
      g.items.forEach(function (it) {
        var a = el('a', it.active ? 'is-active' : '', { href: it.href, 'aria-current': it.active ? 'page' : false });
        if (it.icon) a.append(icon(it.icon, 'icon-16 mr-8', base));
        a.append(document.createTextNode(it.label));
        links.append(a);
      });
      if (!g.label) { nav.append(links); return; }
      var det = el('details', 'sidebar-group', { open: true });
      var sum = el('summary', 'sidebar-group-summary', { 'data-sidebar-group-toggle': '1' });
      sum.append(el('span', '', { text: g.label }), icon('chevron-down', 'icon-14 ml-auto', base));
      det.append(sum, links);
      nav.append(det);
    });
    aside.append(head, nav);
    return aside;
  }

  window.ui = window.ui || {};
  window.ui.dom = { el: el, icon: icon, topbar: topbar, sidebar: sidebar, account: account, dswitch: dswitch };
})();
