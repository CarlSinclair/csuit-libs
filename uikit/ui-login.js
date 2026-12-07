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
            if (done || busy) return;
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

  function init() {
    bind(document);
  }

  window.UILogin = { bind: bind };

  if (document.readyState === "loading") document.addEventListener("DOMContentLoaded", init);
  else init();
  document.addEventListener("ui:page", init);
})();
