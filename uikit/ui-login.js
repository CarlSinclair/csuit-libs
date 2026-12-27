(function () {
  function csrfHeader(trigger) {
    var meta = document.querySelector('meta[name="csrf-token"]');
    return trigger.getAttribute("data-csrf") || (meta && meta.content) || "";
  }

  function bindTelegram(trigger) {
    if (trigger.dataset.tgBound === "1") return;
    trigger.dataset.tgBound = "1";

    var scope = trigger.closest("[data-tg-scope]") || document;
    var startURL = trigger.getAttribute("data-start") || "/auth/telegram/start";
    var pollURL = trigger.getAttribute("data-poll") || "/auth/telegram/poll";
    var method = (trigger.getAttribute("data-method") || "GET").toUpperCase();
    var dialog = scope.querySelector("[data-tg-confirm]");
    var go = dialog ? dialog.querySelector("[data-tg-go]") : null;
    var cancel = dialog ? dialog.querySelector("[data-tg-cancel]") : null;
    var box = scope.querySelector("[data-tg-status]");
    var text = box ? box.querySelector("[data-tg-status-text]") : null;
    var web = scope.querySelector("[data-tg-web]");
    var timer = null;

    function say(key) {
      var msg = trigger.getAttribute("data-msg-" + key) || trigger.getAttribute("data-msg-waiting") || "";
      if (text) text.textContent = msg;
      if (box) box.hidden = false;
    }

    function stop() {
      if (timer) {
        clearInterval(timer);
        timer = null;
      }
      trigger.disabled = false;
    }

    function start() {
      var opts = { method: method, credentials: "same-origin", cache: "no-store", headers: {} };
      if (method !== "GET") {
        var token = csrfHeader(trigger);
        if (token) opts.headers["X-CSRF-Token"] = token;
        opts.headers["Content-Type"] = "application/json";
        opts.body = "{}";
      }
      return fetch(startURL, opts).then(function (r) {
        return r.json().then(function (j) {
          return { ok: r.ok, j: j };
        });
      });
    }

    function launch() {
      stop();
      trigger.disabled = true;
      say("waiting");
      start()
        .then(function (res) {
          if (!res.ok || !res.j.token) throw new Error(res.j.error || "error");
          if (web) {
            web.href = res.j.web;
            web.hidden = false;
          }
          window.location.href = res.j.app;
          var tries = 0;
          var busy = false;
          var done = false;
          var tick = function () {
            if (done || busy || document.hidden) return;
            tries++;
            if (tries > 300) {
              done = true;
              stop();
              say("expired");
              return;
            }
            busy = true;
            var ctl = window.AbortController ? new AbortController() : null;
            var killer = ctl ? setTimeout(function () { ctl.abort(); }, 4000) : 0;
            fetch(pollURL + "?t=" + encodeURIComponent(res.j.token), {
              credentials: "same-origin",
              cache: "no-store",
              signal: ctl ? ctl.signal : undefined,
              headers: { "X-Login-Secret": res.j.secret }
            })
              .then(function (r) {
                if (r.redirected) {
                  done = true;
                  clearInterval(timer);
                  timer = null;
                  window.location.href = r.url;
                  return null;
                }
                return r.json();
              })
              .then(function (p) {
                if (!p || done) return;
                if (p.status === "approved" && p.next) {
                  done = true;
                  stop();
                  window.location.href = p.next;
                } else if (p.status === "awaiting") say("awaiting");
                else if (p.status === "rejected") {
                  done = true;
                  stop();
                  say("rejected");
                } else if (p.status === "expired") {
                  done = true;
                  stop();
                  say("expired");
                }
              })
              .catch(function () {})
              .then(function () {
                clearTimeout(killer);
                busy = false;
              });
          };
          timer = setInterval(tick, 1000);
          var resume = function () {
            if (done || document.visibilityState === "hidden") return;
            busy = false;
            tick();
          };
          document.addEventListener("visibilitychange", resume);
          window.addEventListener("focus", resume);
          window.addEventListener("pageshow", resume);
        })
        .catch(function () {
          stop();
          say("error");
        });
    }

    trigger.addEventListener("click", function (e) {
      e.preventDefault();
      if (dialog && typeof dialog.showModal === "function") dialog.showModal();
      else launch();
    });
    if (go)
      go.addEventListener("click", function () {
        if (dialog && dialog.open) dialog.close();
        launch();
      });
    if (cancel)
      cancel.addEventListener("click", function () {
        if (dialog && dialog.open) dialog.close();
      });
  }

  function bind(root) {
    var triggers = (root || document).querySelectorAll("[data-tg-login]");
    for (var i = 0; i < triggers.length; i++) bindTelegram(triggers[i]);
  }



  function bindForm(form) {
    if (!form || form.dataset.authLoginBound === "1") return;

    var actionField = form.querySelector('input[name="action"]');
    var trigger = form.querySelector("[data-magic-trigger]");
    var dialog = form.querySelector("[data-magic-confirm]");
    var email = form.querySelector('input[name="email"]');
    var pwd = form.querySelector('input[name="password"]');
    if (!actionField || !trigger) return;

    form.dataset.authLoginBound = "1";

    var send = dialog ? dialog.querySelector("[data-magic-send]") : null;
    var cancel = dialog ? dialog.querySelector("[data-magic-cancel]") : null;

    function resetAction() {
      actionField.value = "password";
    }

    function submitMagic(attempt) {
      var blocked = form.querySelector('button[type="submit"].is-disabled, button[type="submit"][disabled]');
      if (blocked && (attempt || 0) < 40) {
        setTimeout(function () { submitMagic((attempt || 0) + 1); }, 100);
        return;
      }
      actionField.value = "magic";
      if (typeof form.requestSubmit === "function") form.requestSubmit();
      else form.submit();
    }

    trigger.addEventListener("click", function () {
      if (email && !email.value.trim()) {
        email.focus();
        return;
      }
      var shown = dialog ? dialog.querySelector("[data-magic-email]") : null;
      if (shown && email) shown.textContent = email.value.trim();
      if (dialog && typeof dialog.showModal === "function") dialog.showModal();
      else submitMagic(0);
    });

    if (send) send.addEventListener("click", function () {
      if (dialog && dialog.open) dialog.close();
      submitMagic(0);
    });

    if (cancel) cancel.addEventListener("click", function () {
      if (dialog && dialog.open) dialog.close();
      resetAction();
    });

    if (dialog) dialog.addEventListener("cancel", resetAction);

    form.addEventListener("submit", function (e) {
      if (actionField.value !== "magic") actionField.value = "password";
      if (actionField.value === "password" && pwd && !pwd.value) {
        e.preventDefault();
        pwd.focus();
      }
    });
  }

  function bindMagic(root) {
    var forms = (root || document).querySelectorAll("form[data-magic-form]");
    for (var i = 0; i < forms.length; i++) bindForm(forms[i]);
  }

  function waitForSubmitEnabled(form, submitBtn, done) {
    var started = Date.now();
    var timeoutMs = 15000;

    function ready() {
      if (!form || !submitBtn) return false;
      if (!submitBtn.disabled && !submitBtn.classList.contains("is-disabled")) return true;
      var captcha = form.querySelector(".captcha-game-container");
      if (!captcha) return true;
      return captcha.classList.contains("solved");
    }

    function tick() {
      if (ready()) {
        done(true);
        return;
      }
      if (Date.now() - started > timeoutMs) {
        console.error("[AUTH] login timed out waiting for CAPTCHA verification.");
        done(false);
        return;
      }
      window.setTimeout(tick, 150);
    }

    tick();
  }

  function demoForm(trigger) {
    var sel = trigger.getAttribute("data-demo-form");
    if (sel) return document.querySelector(sel);
    var forms = document.querySelectorAll("form[data-magic-form]");
    for (var i = 0; i < forms.length; i++) {
      if (forms[i].offsetParent !== null) return forms[i];
    }
    return forms[0] || null;
  }

  function startDemoLogin(trigger) {
    var demoEmail = String(trigger.getAttribute("data-demo-email") || "").trim();
    var demoPassword = String(trigger.getAttribute("data-demo-password") || "");
    if (!demoEmail || !demoPassword) {
      console.error("[AUTH] Demo login requested but demo credentials were not provided.");
      return;
    }
    var target = trigger.getAttribute("href");
    if (target && target.charAt(0) === "#" && target.length > 1) window.location.hash = target.slice(1);

    window.setTimeout(function () {
      var form = demoForm(trigger);
      var emailInput = form && form.querySelector('input[name="email"]');
      var pwdInput = form && form.querySelector('input[name="password"]');
      if (!form || !emailInput || !pwdInput) {
        console.error("[AUTH] Demo login could not find the login form fields.");
        return;
      }
      emailInput.value = demoEmail;
      pwdInput.value = demoPassword;
      var actionField = form.querySelector('input[name="action"]');
      if (actionField) actionField.value = "password";
      [emailInput, pwdInput].forEach(function (el) {
        try {
          el.dispatchEvent(new Event("input", { bubbles: true }));
          el.dispatchEvent(new Event("change", { bubbles: true }));
        } catch (_) {}
      });
      if (form.querySelector(".captcha-game-container") && window.AppCaptcha && typeof window.AppCaptcha.bindAll === "function") {
        window.AppCaptcha.bindAll();
      }
      var submitBtn = form.querySelector('button[type="submit"]');
      waitForSubmitEnabled(form, submitBtn, function (ok) {
        if (!ok) return;
        if (typeof form.requestSubmit === "function") form.requestSubmit(submitBtn || undefined);
        else form.submit();
      });
    }, 80);
  }

  document.addEventListener("click", function (e) {
    var trigger = e.target.closest && e.target.closest("[data-demo-login='1']");
    if (!trigger) return;
    e.preventDefault();
    startDemoLogin(trigger);
  });

  function init() {
    bind(document);
    bindMagic(document);
  }

  window.UILogin = { bind: bind };
  window.AuthLogin = { bindAll: bindMagic };

  if (document.readyState === "loading") document.addEventListener("DOMContentLoaded", init);
  else init();
  document.addEventListener("ui:page", init);
})();
