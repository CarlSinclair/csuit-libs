(function () {
  "use strict";

  window.ui = window.ui || {};

  var overlay = null;
  var box = null;
  var els = {};
  var current = null;

  function data(name) {
    var v = (document.body && document.body.dataset[name]) || "";
    if (!v) { var src = document.getElementById("dlg-i18n"); v = (src && src.dataset[name]) || ""; }
    if (v || typeof window.t !== "function" || name.indexOf("i18nDlg") !== 0) return v;
    var key = "js.dlg_" + name.slice(7).replace(/[A-Z]/g, function (c, i) { return (i ? "_" : "") + c.toLowerCase(); });
    var r = window.t(key);
    return r === key ? "" : r;
  }

  function make(tag, cls, text) {
    var n = document.createElement(tag);
    if (cls) n.className = cls;
    if (text !== undefined) n.textContent = text;
    return n;
  }

  function csrf() {
    var meta = document.querySelector('meta[name="csrf-token"]');
    return meta ? meta.getAttribute("content") : "";
  }

  var stack = [];

  function createModal(titleText) {
    var m = { isOpen: false, onCancel: null };
    m.el = make("div", "modal");
    m.el.setAttribute("role", "dialog");
    m.el.setAttribute("aria-modal", "true");
    var box = make("div", "modal-content");
    var head = make("div", "modal-header");
    m.title = make("h2", null, titleText || "");
    head.appendChild(m.title);
    m.body = make("div", "modal-body");
    m.foot = make("div", "modal-footer");
    box.appendChild(head);
    box.appendChild(m.body);
    box.appendChild(m.foot);
    m.el.appendChild(box);
    (document.querySelector("[data-dialog-root]") || document.body).appendChild(m.el);
    var focus = null;
    m.show = function () {
      if (m.isOpen) return;
      focus = document.activeElement;
      m.isOpen = true;
      m.el.classList.add("js-open");
      stack.push(m);
    };
    m.hide = function () {
      if (!m.isOpen) return;
      m.isOpen = false;
      m.el.classList.remove("js-open");
      var i = stack.indexOf(m);
      if (i >= 0) stack.splice(i, 1);
      if (focus && focus.focus) {
        try { focus.focus(); } catch (err) { console.warn("dialogs: focus restore failed", err); }
      }
    };
    m.dismiss = function () {
      m.hide();
      if (m.onCancel) m.onCancel();
    };
    m.el.addEventListener("click", function (e) {
      if (e.target === m.el) m.dismiss();
    });
    return m;
  }

  document.addEventListener("keydown", function (e) {
    if (e.key === "Escape" && stack.length) stack[stack.length - 1].dismiss();
  });

  function build() {
    if (overlay) return;
    var m = createModal("");
    overlay = m.el;
    overlay.id = "app-dialog";
    box = m;
    els.title = m.title;
    els.message = make("p");
    els.fields = make("div", "stack");
    m.body.appendChild(els.message);
    m.body.appendChild(els.fields);
    els.cancel = make("button", "btn btn-secondary");
    els.cancel.type = "button";
    els.ok = make("button", "btn btn-danger");
    els.ok.type = "button";
    m.foot.appendChild(els.cancel);
    m.foot.appendChild(els.ok);
    els.cancel.addEventListener("click", function () { close(false); });
    els.ok.addEventListener("click", function () { close(true); });
    m.onCancel = function () { finish(false); };
    overlay.addEventListener("keydown", function (e) {
      if (e.key === "Enter" && e.target.tagName === "INPUT") {
        e.preventDefault();
        close(true);
      }
    });
  }

  function collect() {
    var out = {};
    els.fields.querySelectorAll("input").forEach(function (i) { out[i.name] = i.value; });
    return out;
  }

  function close(accepted) {
    if (!current) return;
    box.hide();
    finish(accepted);
  }

  function finish(accepted) {
    if (!current) return;
    var job = current;
    current = null;
    var values = collect();
    els.fields.textContent = "";
    if (accepted) {
      try {
        if (job.action) run(job.action);
        else if (job.onAccept) job.onAccept(job.fields ? values : (job.prompt ? values.value : undefined));
      } catch (err) {
        console.error("dialogs: action failed", err);
        if (window.showFlash) window.showFlash("error", data("i18nDlgAlertTitle"), data("err"));
      }
    } else if (job.onCancel) {
      job.onCancel();
    }
  }

  function addField(f) {
    var group = make("div", "form-group");
    var id = "app-dialog-" + f.name;
    if (f.label) {
      var l = make("label", null, f.label);
      l.htmlFor = id;
      group.appendChild(l);
    }
    var input = make("input", "crud-input form-control");
    input.id = id;
    input.name = f.name;
    input.type = f.type || "text";
    input.value = f.value || "";
    input.autocomplete = f.autocomplete || "off";
    if (f.inputmode) input.inputMode = f.inputmode;
    group.appendChild(input);
    els.fields.appendChild(group);
    return input;
  }

  function show(job) {
    build();
    if (current) close(false);
    current = job;
    els.title.textContent = job.title;
    els.message.textContent = job.message;
    els.message.hidden = !job.message;
    els.fields.textContent = "";
    var first = null;
    (job.fields || []).forEach(function (f) {
      var input = addField(f);
      if (!first) first = input;
    });
    els.cancel.hidden = !!job.alertOnly;
    els.cancel.textContent = data("i18nDlgCancel");
    els.ok.textContent = job.actionLabel;
    els.ok.className = "btn " + (job.danger ? "btn-danger" : "btn-primary");
    box.show();
    if (first) {
      first.focus();
      first.select();
    } else {
      els.ok.focus();
    }
  }

  function run(action) {
    var method = (action.method || "DELETE").toUpperCase();
    if (!action.url) {
      console.error("dialogs: action has no url");
      if (window.showFlash) window.showFlash("error", data("i18nDlgAlertTitle"), data("err"));
      return;
    }
    var headers = { "X-CSRF-Token": csrf() };
    var opts = { method: method, headers: headers, credentials: "same-origin" };
    if (action.data && method !== "GET") {
      headers["Content-Type"] = "application/json";
      opts.body = JSON.stringify(action.data);
    }
    fetch(action.url, opts)
      .then(function (r) {
        if (r.status === 204) return {};
        return r.json().catch(function () { return {}; }).then(function (j) {
          if (!r.ok) {
            var msg = (j.flash && j.flash.message) || j.error || data("err");
            throw new Error(msg);
          }
          return j;
        });
      })
      .then(function (j) {
        if (j.flash && window.showFlash) window.showFlash(j.flash.type, j.flash.title, j.flash.message, j.flash.duration);
        if (action.callback) setTimeout(function () { action.callback(j); }, 300);
        if (action.redirect) setTimeout(function () { window.location.href = action.redirect; }, 300);
        else if (!action.callback && window.ui.reload) window.ui.reload();
      })
      .catch(function (err) {
        console.error("dialogs: action request failed", method, action.url, err);
        if (window.showFlash) window.showFlash("error", data("i18nDlgAlertTitle"), err.message || data("err"));
      });
  }

  function confirm(message, onConfirm, options) {
    var o = options || {};
    show({
      title: o.title || data("i18nDlgConfirmTitle"),
      message: message,
      actionLabel: o.actionLabel || data("i18nDlgConfirmButton"),
      danger: o.danger !== false,
      onAccept: onConfirm,
      action: o.action,
      onCancel: o.onCancel
    });
  }

  function prompt(message, defaultValue, onSubmit, options) {
    var o = options || {};
    show({
      title: o.title || data("i18nDlgConfirmTitle"),
      message: message,
      actionLabel: o.actionLabel || data("i18nDlgConfirmButton"),
      danger: false,
      prompt: true,
      fields: [{ name: "value", value: defaultValue }],
      onAccept: function (v) { onSubmit(v.value); },
      onCancel: o.onCancel
    });
  }

  function alertBox(message, options) {
    var o = options || {};
    show({
      title: o.title || data("i18nDlgAlertTitle"),
      message: message,
      actionLabel: data("i18nDlgOk"),
      danger: false,
      alertOnly: true
    });
  }

  function verify(message, fields, onSubmit, options) {
    var o = options || {};
    show({
      title: o.title || data("i18nDlgConfirmTitle"),
      message: message,
      actionLabel: o.actionLabel || data("i18nDlgConfirmButton"),
      danger: o.danger === true,
      fields: fields,
      onAccept: onSubmit,
      onCancel: o.onCancel
    });
  }

  function confirmForm(e, form, message, options) {
    if (form.dataset.dlgConfirmed === "1") {
      delete form.dataset.dlgConfirmed;
      return true;
    }
    e.preventDefault();
    var submitter = e.submitter;
    var o = options || {};
    var resubmit = function (values) {
      Object.keys(values || {}).forEach(function (k) {
        var h = form.querySelector('input[type="hidden"][data-dlg-field="' + k + '"]');
        if (!h) {
          h = document.createElement("input");
          h.type = "hidden";
          h.name = k;
          h.setAttribute("data-dlg-field", k);
          form.appendChild(h);
        }
        h.value = values[k];
      });
      form.dataset.dlgConfirmed = "1";
      if (form.requestSubmit) {
        if (submitter) form.requestSubmit(submitter);
        else form.requestSubmit();
      } else {
        form.submit();
      }
    };
    if (o.fields) verify(message, o.fields, resubmit, o);
    else confirm(message, function () { resubmit(); }, o);
    return false;
  }

  function verifyFields(form) {
    var names = (form.getAttribute("data-verify-fields") || "").split(",").map(function (s) { return s.trim(); }).filter(Boolean);
    return names.map(function (n) {
      if (n === "password") return { name: "password", type: "password", autocomplete: "current-password", label: form.getAttribute("data-verify-label-password") || "" };
      return { name: "totp_code", autocomplete: "one-time-code", inputmode: "numeric", label: form.getAttribute("data-verify-label-code") || "" };
    });
  }

  document.addEventListener("submit", function (e) {
    var form = e.target.closest ? e.target.closest("form[data-verify]") : null;
    if (!form || e.defaultPrevented) return;
    confirmForm(e, form, form.getAttribute("data-verify"), {
      title: form.getAttribute("data-verify-title") || undefined,
      danger: form.hasAttribute("data-verify-danger"),
      fields: verifyFields(form)
    });
  }, true);

  document.addEventListener("submit", function (e) {
    var form = e.target.closest ? e.target.closest("form[data-confirm]") : null;
    if (!form || e.defaultPrevented) return;
    confirmForm(e, form, form.getAttribute("data-confirm") || "");
  });

  document.addEventListener("click", function (e) {
    var btn = e.target.closest ? e.target.closest("[data-confirm-action]") : null;
    if (!btn) return;
    e.preventDefault();
    e.stopPropagation();
    var url = btn.getAttribute("data-action-url") || btn.getAttribute("href");
    confirm(btn.getAttribute("data-confirm-message") || data("i18nDlgConfirmMessage"), null, {
      title: btn.getAttribute("data-confirm-title") || undefined,
      actionLabel: btn.getAttribute("data-confirm-button") || undefined,
      action: { method: btn.getAttribute("data-method") || "DELETE", url: url, redirect: btn.getAttribute("data-redirect") || "" }
    });
  });

  var hintModal = null;

  function hintBody(node, text) {
    var re = /\[([^\]]+)\]\((https:\/\/[^)\s]+)\)/g;
    node.textContent = "";
    var last = 0;
    var m;
    while ((m = re.exec(text)) !== null) {
      if (m.index > last) node.appendChild(document.createTextNode(text.slice(last, m.index)));
      var a = make("a", null, m[1]);
      a.href = m[2];
      a.target = "_blank";
      a.rel = "noopener noreferrer";
      node.appendChild(a);
      last = m.index + m[0].length;
    }
    if (last < text.length) node.appendChild(document.createTextNode(text.slice(last)));
  }

  function hint(title, body, href, label, video, poster, images) {
    if (!hintModal) {
      hintModal = createModal("");
      hintModal.el.id = "app-hint";
      hintModal.text = make("p", "ui-hint-body");
      hintModal.body.appendChild(hintModal.text);
      hintModal.media = make("div");
      hintModal.body.appendChild(hintModal.media);
      hintModal.link = make("a", "btn");
      hintModal.link.hidden = true;
      hintModal.body.appendChild(hintModal.link);
      var close = make("button", "btn btn-secondary", data("i18nDlgOk"));
      close.type = "button";
      close.addEventListener("click", function () { hintModal.hide(); });
      hintModal.foot.appendChild(close);
    }
    hintModal.title.textContent = title || "";
    hintBody(hintModal.text, body || "");
    hintModal.media.textContent = "";
    if (video) {
      var clip = make("video", "ui-hint-video");
      clip.src = video;
      if (poster) clip.poster = poster;
      clip.autoplay = true;
      clip.loop = true;
      clip.muted = true;
      clip.playsInline = true;
      clip.addEventListener("error", function () { console.warn("ui: hint video failed to load", video); clip.remove(); });
      hintModal.media.appendChild(clip);
    }
    (images || "").split(" ").forEach(function (src) {
      if (!src) return;
      var shot = make("img", "ui-hint-video");
      shot.alt = title || "";
      shot.addEventListener("error", function () { console.warn("ui: hint image failed to load", src); shot.remove(); });
      shot.src = src;
      hintModal.media.appendChild(shot);
    });
    hintModal.link.hidden = !href;
    if (href) {
      hintModal.link.href = href;
      hintModal.link.textContent = label || "";
    }
    hintModal.show();
  }

  document.addEventListener("click", function (e) {
    var a = e.target.closest ? e.target.closest("a.module-hint[data-hint-body], a.module-hint[data-hint-title]") : null;
    if (!a) return;
    e.preventDefault();
    e.stopPropagation();
    hint(a.getAttribute("data-hint-title") || "", a.getAttribute("data-hint-body") || a.getAttribute("aria-label") || "", a.getAttribute("data-hint-link"), a.getAttribute("data-hint-link-label"), a.getAttribute("data-hint-video"), a.getAttribute("data-hint-poster"), a.getAttribute("data-hint-images"));
  }, true);

  function offer(href) {
    fetch(href, { credentials: "same-origin", headers: { "Accept": "text/html" } }).then(function (r) {
      return r.text();
    }).then(function (text) {
      var doc = new DOMParser().parseFromString(text, "text/html");
      var el = doc.querySelector(".upsell-backdrop");
      if (!el) throw new Error("no offer in the answer");
      var sheet = doc.querySelector('link[href*="ui-upsell.css"]');
      if (sheet && !document.querySelector('link[href*="ui-upsell.css"]')) document.head.appendChild(document.adoptNode(sheet));
      if (hintModal) hintModal.hide();
      var from = document.activeElement;
      var m = { dismiss: function () {
        var i = stack.indexOf(m);
        if (i >= 0) stack.splice(i, 1);
        el.remove();
        if (from && from.focus) from.focus();
      } };
      el = document.adoptNode(el);
      el.addEventListener("click", function (e) {
        if (e.target !== el && !(e.target.closest && e.target.closest(".close-x, .upsell-foot a"))) return;
        e.preventDefault();
        m.dismiss();
      });
      document.body.appendChild(el);
      stack.push(m);
      el.querySelectorAll("video").forEach(function (v) {
        v.muted = true;
        var p = v.play();
        if (p) p.catch(function (err) { console.warn("ui: demo did not start", err); });
      });
      var close = el.querySelector(".close-x");
      if (close) close.focus();
    }).catch(function (err) {
      console.error("ui: the offer could not be opened here", err);
      window.location.assign(href);
    });
  }

  document.addEventListener("click", function (e) {
    if (e.defaultPrevented || e.button || e.metaKey || e.ctrlKey || e.shiftKey) return;
    var a = e.target.closest ? e.target.closest('a[href^="/upgrade?"]') : null;
    if (!a || a.target === "_blank") return;
    e.preventDefault();
    e.stopPropagation();
    offer(a.getAttribute("href"));
  }, true);

  window.ui.hint = hint;
  window.ui.modal = createModal;
  window.ui.confirm = confirm;
  window.ui.prompt = prompt;
  window.ui.alert = alertBox;
  window.ui.verify = verify;
  window.ui.confirmForm = confirmForm;
  window.appConfirm = confirm;
  window.appPrompt = prompt;
  window.appAlert = alertBox;
  window.appConfirmForm = confirmForm;
  window.confirmModal = {
    open: function (o) { confirm(o.message, typeof o.action === "function" ? o.action : null, { title: o.title, actionLabel: o.actionLabel, danger: o.actionClass !== "btn-primary", action: typeof o.action === "object" ? o.action : null }); },
    close: function () { if (current) close(false); },
    execute: run
  };
})();
