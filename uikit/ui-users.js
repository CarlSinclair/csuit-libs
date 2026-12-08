(function () {
  function el(tag, attrs, ...kids) {
    const n = document.createElement(tag);
    if (attrs) for (const [k, v] of Object.entries(attrs)) {
      if (v === null || v === undefined || v === false) continue;
      if (k === 'text') n.textContent = v;
      else if (k === 'class') n.className = v;
      else n.setAttribute(k, v === true ? '' : v);
    }
    for (const c of kids.flat()) if (c) n.append(c);
    return n;
  }

  function mount(root, opts) {
    const t = opts.t;
    const base = opts.api.replace(/\/$/, '');
    const headers = Object.assign({ 'Content-Type': 'application/json', 'X-CS-Req': '1' }, opts.headers || {});
    let meta = null;
    let self = 0;
    let page = 1;
    const PER = 25;

    async function call(method, path, body) {
      const res = await fetch(base + path, { method, headers, credentials: 'same-origin', body: body === undefined ? undefined : JSON.stringify(body) });
      if (res.status === 204) return {};
      let data = {};
      try {
        data = await res.json();
      } catch (ex) {
        console.error('userkit: unreadable response', method, path, res.status, ex);
      }
      if (!res.ok) {
        const e = new Error((data.error && data.error.code) || 'internal');
        e.code = e.message;
        throw e;
      }
      return data;
    }

    function say(msg, bad) {
      if (opts.toast) opts.toast(msg, bad);
    }

    function failed(ex, what) {
      console.error('userkit: ' + what, ex);
      say(t('userkit_err_' + (ex.code || 'internal')) || t('userkit_err_internal'), true);
    }

    function credentialNote(cred) {
      if (!cred) return;
      if (cred.emailed) say(t('userkit_emailed'));
      else if (cred.link) opts.showLink ? opts.showLink(cred.link) : window.prompt(t('userkit_link'), cred.link);
    }

    function roleSelect(value) {
      const s = el('select', { 'aria-label': t('userkit_role') }, meta.roles.map((r) => el('option', { value: r.name, text: t('userkit_role_' + r.name) })));
      s.value = value || meta.defaultRole;
      return s;
    }

    function pageBoxes(granted) {
      if (!meta.pages.length) return null;
      const set = new Set(granted || []);
      const boxes = meta.pages.map((k) => {
        const cb = el('input', { type: 'checkbox', value: k, id: 'uk-pg-' + k });
        cb.checked = set.has(k);
        return el('label', { class: 'uk-check', for: 'uk-pg-' + k }, cb, el('span', { text: t('userkit_page_' + k) }));
      });
      const wrap = el('fieldset', { class: 'uk-pages' }, el('legend', { text: t('userkit_pages') }), boxes);
      wrap.value = () => Array.from(wrap.querySelectorAll('input:checked')).map((i) => i.value);
      return wrap;
    }

    function labelled(id, key, input) {
      return el('div', { class: 'form-group' }, el('label', { for: id, text: t(key) }), input);
    }

    function dialog(title, body) {
      const modal = el('div', { class: 'modal js-open', role: 'dialog', 'aria-modal': 'true', 'aria-label': title });
      const close = () => {
        if (modal.isConnected) modal.remove();
      };
      modal.close = close;
      const overlay = el('button', { type: 'button', class: 'modal-close-overlay', tabindex: '-1', 'aria-hidden': 'true' });
      overlay.addEventListener('click', close);
      const x = el('button', { type: 'button', class: 'btn btn-icon-only btn-secondary modal-close', title: t('userkit_cancel'), 'aria-label': t('userkit_cancel') });
      const svg = document.createElementNS('http://www.w3.org/2000/svg', 'svg');
      svg.setAttribute('class', 'icon');
      svg.setAttribute('aria-hidden', 'true');
      const use = document.createElementNS('http://www.w3.org/2000/svg', 'use');
      use.setAttribute('href', '/static/ui/ui-icons.svg#fa-x');
      svg.append(use);
      x.append(svg);
      x.addEventListener('click', close);
      modal.append(overlay, el('div', { class: 'modal-content', role: 'document' }, x, el('div', { class: 'modal-header' }, el('h2', { text: title })), body));
      document.body.append(modal);
      const first = modal.querySelector('input:not([type=checkbox]),select,textarea');
      if (first) first.focus();
      return modal;
    }

    function cancelBtn(dlgRef) {
      const b = el('button', { type: 'button', class: 'btn btn-secondary', text: t('userkit_cancel') });
      b.addEventListener('click', () => dlgRef().close());
      return b;
    }

    function addForm() {
      const name = el('input', { type: 'text', id: 'uk-name', maxlength: '120', autocomplete: 'off' });
      const email = el('input', { type: 'email', id: 'uk-email', required: true, autocomplete: 'off' });
      const pw = meta.passwordMode ? el('input', { type: 'password', id: 'uk-pw', required: true, autocomplete: 'new-password', minlength: String(meta.minPassword) }) : null;
      const role = roleSelect();
      role.id = 'uk-role';
      const pages = pageBoxes(meta.defaultPages);
      const submit = el('button', { type: 'submit', class: 'btn btn-primary', text: t('userkit_create') });
      let dlg = null;
      const form = el('form', null, meta.hasName && labelled('uk-name', 'userkit_name', name), labelled('uk-email', 'userkit_email', email), pw && labelled('uk-pw', 'userkit_password', pw), labelled('uk-role', 'userkit_role', role), pages, el('div', { class: 'modal-footer' }, cancelBtn(() => dlg), submit));
      dlg = dialog(t('userkit_add'), form);
      form.addEventListener('submit', async (e) => {
        e.preventDefault();
        submit.disabled = true;
        try {
          const body = { email: email.value, role: role.value };
          if (meta.hasName) body.name = name.value;
          if (pw) body.password = pw.value;
          if (pages) body.pages = pages.value();
          const res = await call('POST', '/', body);
          dlg.close();
          credentialNote(res.credential);
          load();
        } catch (ex) {
          failed(ex, 'create user');
        } finally {
          submit.disabled = false;
        }
      });
    }

    function editForm(u) {
      const role = roleSelect(u.role);
      role.id = 'uk-erole';
      const pages = pageBoxes(u.pages);
      const dis = el('input', { type: 'checkbox', id: 'uk-dis' });
      dis.checked = !!u.disabled;
      const disLabel = el('label', { class: 'uk-check', for: 'uk-dis' }, dis, el('span', { text: t('userkit_disabled') }));
      const submit = el('button', { type: 'submit', class: 'btn btn-primary', text: t('userkit_save') });
      let dlg = null;
      const form = el('form', null, labelled('uk-erole', 'userkit_role', role), pages, meta.canDisable && disLabel, el('div', { class: 'modal-footer' }, cancelBtn(() => dlg), submit));
      dlg = dialog(u.name || u.email, form);
      form.addEventListener('submit', async (e) => {
        e.preventDefault();
        submit.disabled = true;
        try {
          const body = { role: role.value };
          if (meta.canDisable) body.disabled = dis.checked;
          if (pages) body.pages = pages.value();
          await call('PATCH', '/' + u.id, body);
          dlg.close();
          say(t('userkit_saved'));
          load();
        } catch (ex) {
          failed(ex, 'update user ' + u.id);
        } finally {
          submit.disabled = false;
        }
      });
    }

    function resetForm(u) {
      if (!meta.passwordMode) {
        confirmThen(t('userkit_reset_confirm'), async () => {
          try {
            const res = await call('POST', '/' + u.id + '/reset', {});
            credentialNote(res.credential);
          } catch (ex) {
            failed(ex, 'reset user ' + u.id);
          }
        });
        return;
      }
      const pw = el('input', { type: 'password', id: 'uk-rpw', required: true, autocomplete: 'new-password', minlength: String(meta.minPassword) });
      const submit = el('button', { type: 'submit', class: 'btn btn-primary', text: t('userkit_save') });
      let dlg = null;
      const form = el('form', null, labelled('uk-rpw', 'userkit_password', pw), el('div', { class: 'modal-footer' }, cancelBtn(() => dlg), submit));
      dlg = dialog(u.name || u.email, form);
      form.addEventListener('submit', async (e) => {
        e.preventDefault();
        submit.disabled = true;
        try {
          await call('POST', '/' + u.id + '/reset', { password: pw.value });
          dlg.close();
          say(t('userkit_saved'));
        } catch (ex) {
          failed(ex, 'reset user ' + u.id);
        } finally {
          submit.disabled = false;
        }
      });
    }

    function confirmThen(message, run) {
      if (opts.confirm) {
        opts.confirm(message, run);
        return;
      }
      const yes = el('button', { type: 'button', class: 'btn btn-danger', text: t('userkit_confirm') });
      const no = el('button', { type: 'button', class: 'btn btn-secondary', text: t('userkit_cancel') });
      const dlg = dialog(message, el('div', { class: 'modal-footer' }, no, yes));
      no.addEventListener('click', () => dlg.close());
      yes.addEventListener('click', () => {
        dlg.close();
        run();
      });
    }

    function iconButton(label, glyph, onClick, danger) {
      const b = el('button', { type: 'button', class: 'btn btn-icon-only' + (danger ? ' btn-danger' : ''), title: label, 'aria-label': label });
      if (opts.icon) b.append(opts.icon(glyph));
      else b.textContent = label;
      b.addEventListener('click', onClick);
      return b;
    }

    function row(u) {
      const actions = el('td', { class: 'uk-actions' }, iconButton(t('userkit_edit'), 'fa-pen', () => editForm(u)), iconButton(t('userkit_reset'), 'fa-key', () => resetForm(u)));
      if (u.id !== self) {
        actions.append(iconButton(t('userkit_delete'), 'fa-trash', () => confirmThen(t('userkit_delete_confirm'), async () => {
          try {
            await call('DELETE', '/' + u.id);
            say(t('userkit_deleted'));
            load();
          } catch (ex) {
            failed(ex, 'delete user ' + u.id);
          }
        }), true));
      }
      const state = el('td', null, el('span', { class: 'badge', text: t('userkit_role_' + u.role) }), u.disabled ? el('span', { class: 'badge badge-failed', text: t('userkit_disabled') }) : null);
      const cells = [meta.hasName && el('td', { text: u.name || '' }), el('td', { text: u.email }), state];
      if (opts.columns) for (const c of opts.columns) cells.push(el('td', { text: c.render(u) }));
      return el('tr', null, cells, actions);
    }

    async function load() {
      let data;
      try {
        if (!meta) meta = await call('GET', '/meta');
        data = await call('GET', '/?per=' + PER + '&page=' + page);
        const pages = Math.max(1, Math.ceil(data.total / PER));
        if (page > pages) {
          page = pages;
          data = await call('GET', '/?per=' + PER + '&page=' + page);
        }
      } catch (ex) {
        failed(ex, 'list users');
        return;
      }
      self = data.self;
      const head = ['userkit_name', 'userkit_email', 'userkit_role'].filter((k) => meta.hasName || k !== 'userkit_name').map((k) => el('th', { text: t(k) }));
      if (opts.columns) for (const c of opts.columns) head.push(el('th', { text: t(c.label) }));
      head.push(el('th', { text: '' }));
      const addBtn = el('button', { type: 'button', class: 'btn btn-icon-only', title: t('userkit_add'), 'aria-label': t('userkit_add') });
      if (opts.icon) addBtn.append(opts.icon('fa-plus'));
      else addBtn.textContent = t('userkit_add');
      addBtn.addEventListener('click', addForm);
      const body = el('tbody', null, data.users.map(row));
      const pages = Math.max(1, Math.ceil(data.total / PER));
      let pager = null;
      if (pages > 1) {
        const prev = el('button', { type: 'button', class: 'btn btn-sm', text: t('userkit_prev'), disabled: page <= 1 });
        const next = el('button', { type: 'button', class: 'btn btn-sm', text: t('userkit_next'), disabled: page >= pages });
        prev.addEventListener('click', () => { page--; load(); });
        next.addEventListener('click', () => { page++; load(); });
        pager = el('div', { class: 'pager' }, prev, el('span', { class: 'muted', text: t('userkit_page_of').replace('{page}', page).replace('{pages}', pages).replace('{total}', data.total) }), next);
      }
      root.replaceChildren(el('div', { class: 'uk-head' }, el('h2', { text: t('userkit_title') }), addBtn), el('div', { class: 'table-wrap' }, el('table', null, el('thead', null, el('tr', null, head)), body)), pager);
    }

    load();
    return { reload: load };
  }

  window.UserKit = { mount };
})();
