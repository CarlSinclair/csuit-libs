(function () {
  document.querySelectorAll("[data-forgot-send]").forEach(function (btn) {
    var out = null;
    btn.addEventListener("click", function () {
      if (!out) {
        out = document.createElement("small");
        out.setAttribute("aria-live", "polite");
        btn.insertAdjacentElement("afterend", out);
      }
      btn.disabled = true;
      var target = btn.getAttribute("data-forgot-send");
      var from = btn.getAttribute("data-query-from");
      if (from) {
        var src = document.querySelector(from);
        target += (target.indexOf("?") === -1 ? "?" : "&") + (btn.getAttribute("data-query-name") || "value") + "=" + encodeURIComponent(src ? src.value : "");
      }
      fetch(target, { credentials: "same-origin", cache: "no-store" })
        .then(function (r) {
          btn.disabled = false;
          var key = r.ok ? "data-text-sent" : r.status === 429 ? "data-text-wait" : "data-text-failed";
          out.textContent = btn.getAttribute(key) || "";
        })
        .catch(function (err) {
          btn.disabled = false;
          console.warn("email code request failed", err);
          out.textContent = btn.getAttribute("data-text-failed") || "";
        });
    });
  });
})();
(function () {
  var cancelClass = (document.currentScript && document.currentScript.getAttribute("data-cancel-class")) || "btn btn-secondary";
  var cfg = null;
  var base = "";
  var dialog = null;
  var statusEl = null;
  var titleEl = null;
  var choices = null;
  var timer = null;
  var run = 0;
  var steps = [];
  var current = null;

  function make(tag, cls) {
    var n = document.createElement(tag);
    if (cls) n.className = cls;
    return n;
  }

  function call(path, options) {
    options.credentials = "same-origin";
    options.cache = "no-store";
    return fetch(base + path, options)
      .then(function (r) {
        return r.json().then(function (j) {
          return { ok: r.ok, status: r.status, j: j || {} };
        }, function () {
          return { ok: r.ok, status: r.status, j: {} };
        });
      });
  }

  function getJSON(path, headers) {
    return call(path, { headers: headers || {} });
  }

  function post(path, body, type) {
    return call(path, { method: "POST", headers: { "X-CSRF-Token": cfg.csrf || "", "Accept": "application/json", "Content-Type": type }, body: body });
  }

  function build() {
    if (!window.ui || !window.ui.modal) {
      console.error("twofa: ui-dialogs.js is not loaded");
      return;
    }
    dialog = window.ui.modal(cfg.t.title);
    dialog.onCancel = abort;
    titleEl = dialog.title;
    statusEl = make("p");
    choices = make("div");
    choices.hidden = true;
    var cancel = make("button", cancelClass);
    cancel.type = "button";
    cancel.textContent = cfg.t.cancel;
    cancel.addEventListener("click", abort);
    dialog.body.append(statusEl, choices);
    dialog.foot.append(cancel);
  }

  function stop() {
    run++;
    if (timer) {
      clearInterval(timer);
      timer = null;
    }
  }

  function abort() {
    stop();
    current = null;
    if (dialog && dialog.isOpen) dialog.hide();
  }

  function say(key) {
    statusEl.textContent = cfg.t[key] || "";
  }

  function finish(ctx) {
    abort();
    ctx.go();
  }

  function stepDone(name) {
    if (!current) return;
    var ctx = current;
    ctx.done[name] = true;
    var left = cfg.all ? steps.filter(function (s) {
      return !ctx.done[s];
    }) : [];
    if (!left.length) {
      finish(ctx);
      return;
    }
    startStep(left[0]);
  }

  function offer(names) {
    choices.replaceChildren();
    names.forEach(function (name) {
      var b = make("button", "btn");
      b.type = "button";
      b.textContent = cfg.t[name === "totp" ? "code_label" : name + "_send"] || "";
      b.addEventListener("click", function () {
        startStep(name);
      });
      choices.append(b);
    });
    choices.hidden = false;
  }

  function retry(name) {
    offer(cfg.all ? [name] : steps);
  }

  function askCode() {
    say("code_hint");
    var form = make("form");
    var group = make("div", "form-group");
    var label = make("label");
    var input = make("input");
    var ok = make("button", "btn");
    input.id = "tfa-confirm-code";
    input.type = "text";
    input.autocomplete = "one-time-code";
    input.maxLength = 32;
    input.required = true;
    label.htmlFor = input.id;
    label.textContent = cfg.t.code_label || "";
    ok.type = "submit";
    ok.textContent = cfg.t.code_send || "";
    group.append(label, input);
    form.append(group, ok);
    form.addEventListener("submit", function (e) {
      e.preventDefault();
      e.stopPropagation();
      var mine = run;
      ok.disabled = true;
      post("/code", "code=" + encodeURIComponent(input.value.trim()), "application/x-www-form-urlencoded")
        .then(function (res) {
          if (mine !== run) return;
          ok.disabled = false;
          if (res.ok) {
            stepDone("totp");
            return;
          }
          say(res.status === 429 ? "code_wait" : res.status === 400 ? "code_invalid" : "failed");
          input.select();
        })
        .catch(function (err) {
          if (mine !== run) return;
          ok.disabled = false;
          console.warn("code check failed", err);
          say("failed");
        });
    });
    choices.replaceChildren(form);
    choices.hidden = false;
    input.focus();
  }

  function askPasskey(mine) {
    say("passkey_wait");
    var token = "";
    post("/passkey/begin", "{}", "application/json")
      .then(function (res) {
        if (!res.ok) throw new Error("status " + res.status);
        token = res.j.token;
        return navigator.credentials.get({ publicKey: PublicKeyCredential.parseRequestOptionsFromJSON(res.j.options.publicKey) });
      })
      .then(function (cred) {
        if (mine !== run) return null;
        return post("/passkey/finish?t=" + encodeURIComponent(token), JSON.stringify(cred.toJSON()), "application/json");
      })
      .then(function (res) {
        if (mine !== run || !res) return;
        if (!res.ok) throw new Error("status " + res.status);
        stepDone("passkey");
      })
      .catch(function (err) {
        if (mine !== run) return;
        console.warn("passkey check failed", err);
        say(err && err.name === "NotAllowedError" ? "passkey_cancelled" : "passkey_failed");
        retry("passkey");
      });
  }

  function poll(token, secret, mine, name) {
    var tries = 0;
    var busy = false;
    timer = setInterval(function () {
      if (mine !== run || busy) return;
      tries++;
      if (tries > 150) {
        clearInterval(timer);
        timer = null;
        say("expired");
        return;
      }
      busy = true;
      getJSON("/poll?t=" + encodeURIComponent(token), { "X-Login-Secret": secret })
        .then(function (res) {
          busy = false;
          if (mine !== run) return;
          if (!res.ok) {
            clearInterval(timer);
            timer = null;
            say("failed");
          } else if (res.j.status === "approved") {
            clearInterval(timer);
            timer = null;
            stepDone(name);
          } else if (res.j.status === "denied" || res.j.status === "expired") {
            clearInterval(timer);
            timer = null;
            say(res.j.status);
          }
        })
        .catch(function (err) {
          busy = false;
          console.warn("approval check failed", err);
        });
    }, 2000);
  }

  function startStep(name) {
    stop();
    var mine = run;
    choices.hidden = true;
    if (name === "totp") {
      askCode();
      return;
    }
    if (name === "passkey") {
      askPasskey(mine);
      return;
    }
    say(name === "email" ? "email_wait" : "waiting");
    getJSON(name === "email" ? "/email/send" : "/start")
      .then(function (res) {
        if (mine !== run) return;
        if (res.status === 429) {
          say("email_wait");
          return;
        }
        if (!res.ok) throw new Error("status " + res.status);
        say(name === "email" ? "email_sent" : "waiting");
        poll(res.j.token, res.j.secret, mine, name);
      })
      .catch(function (err) {
        if (mine !== run) return;
        console.warn("approval request failed", err);
        say(name === "email" ? "email_failed" : "failed");
      });
  }

  function stepsOf(c, hasField) {
    return ["totp", "telegram", "passkey", "email"].filter(function (name) {
      return c[name] && !(name === "totp" && hasField);
    });
  }

  function begin(c, path, names, go) {
    cfg = c;
    base = path;
    if (!dialog) build();
    if (!dialog) return;
    stop();
    steps = names;
    current = { go: go, done: {} };
    titleEl.textContent = cfg.t.title;
    statusEl.textContent = "";
    choices.hidden = true;
    if (!dialog.isOpen) dialog.show();
    if (cfg.all || steps.length === 1) {
      startStep(steps[0]);
      return;
    }
    offer(steps);
  }

  function wire(form, c, path) {
    var fields = form.querySelectorAll('input[name="totp_code"]');
    var names = stepsOf(c, fields.length > 0);
    fields.forEach(function (i) {
      i.required = c.totp && (c.all || !names.length);
    });
    if (!names.length) return;
    form.addEventListener("submit", function (e) {
      if (form.dataset.tfaOk === "1") return;
      var totp = form.querySelector('input[name="totp_code"]');
      if (!c.all && totp && totp.value.trim() !== "") return;
      e.preventDefault();
      e.stopImmediatePropagation();
      var submitter = e.submitter;
      begin(c, path, names, function () {
        form.dataset.tfaOk = "1";
        if (form.requestSubmit) {
          form.requestSubmit(submitter || undefined);
        } else {
          form.submit();
        }
        delete form.dataset.tfaOk;
      });
    }, true);
  }

  function scan() {
    var loaded = {};
    document.querySelectorAll("form[data-tfa-confirm]").forEach(function (form) {
      if (form.dataset.tfaWired === "1") return;
      form.dataset.tfaWired = "1";
      wireForm(form, loaded);
    });
  }

  function settings(path) {
    return fetch(path + "/config", { credentials: "same-origin", cache: "no-store" })
      .then(function (r) {
        if (!r.ok) throw new Error("status " + r.status);
        return r.json();
      })
      .catch(function (err) {
        console.warn("verification settings unavailable", err);
        return null;
      });
  }

  function wireForm(form, loaded) {
    var path = form.getAttribute("data-tfa-confirm") || "/2fa/confirm";
    if (!loaded[path]) loaded[path] = settings(path);
    loaded[path].then(function (c) {
      if (c) wire(form, c, path);
    });
  }

  window.tfaConfirmScan = scan;
  document.addEventListener("ui:page", scan);
  scan();
})();
