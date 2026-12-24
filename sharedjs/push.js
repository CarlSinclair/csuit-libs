(function () {
  "use strict";
  if (window.csPush) return;
  window.csPush = { version: 2 };

  function attr(name, fallback) {
    var v = document.body ? document.body.getAttribute(name) : null;
    return v === null ? fallback : v;
  }

  function prefix() {
    return attr("data-push-prefix", "/push");
  }

  function inScope() {
    var scope = attr("data-push-scope", "");
    return !scope || !!document.querySelector(scope);
  }

  function csrfToken() {
    var meta = document.querySelector('meta[name="csrf-token"]');
    if (meta && meta.content) return meta.content;
    var input = document.querySelector('input[name="csrf_token"]');
    return input ? input.value : "";
  }

  function b64(s) {
    var pad = "=".repeat((4 - (s.length % 4)) % 4);
    var raw = atob((s + pad).replace(/-/g, "+").replace(/_/g, "/"));
    var out = new Uint8Array(raw.length);
    for (var i = 0; i < raw.length; i++) out[i] = raw.charCodeAt(i);
    return out;
  }

  function json(r) {
    if (!r.ok) throw new Error("HTTP " + r.status);
    return r.json();
  }

  function post(path, body) {
    return fetch(prefix() + path, {
      method: "POST",
      credentials: "same-origin",
      headers: { "Content-Type": "application/json", "X-CSRF-Token": csrfToken() },
      body: JSON.stringify(body)
    }).then(json);
  }

  function reportBlocked() {
    try {
      if (sessionStorage.getItem("push-sw-blocked-shown")) return;
      sessionStorage.setItem("push-sw-blocked-shown", "1");
    } catch (err) {
      console.warn("push: sessionStorage unavailable", err);
    }
    var title = attr("data-push-sw-blocked-title", "");
    var msg = attr("data-push-sw-blocked-body", "");
    if (window.showFlash && (title || msg)) window.showFlash("warning", title, msg, 0);
  }

  function register() {
    return navigator.serviceWorker.register("/sw.js").catch(function (err) {
      console.error("push: service worker registration failed", err);
      if (err && err.name === "SecurityError") reportBlocked();
      return null;
    });
  }

  function subscribe(reg) {
    var permission = Notification.permission === "default"
      ? Notification.requestPermission()
      : Promise.resolve(Notification.permission);
    return permission.then(function (perm) {
      if (perm !== "granted") {
        console.info("push: permission not granted, permission=" + perm);
        return;
      }
      return fetch(prefix() + "/key", { credentials: "same-origin" }).then(json).then(function (k) {
        return reg.pushManager.subscribe({ userVisibleOnly: true, applicationServerKey: b64(k.key) });
      }).then(function (sub) {
        var j = sub.toJSON();
        return post("/subscribe", { endpoint: j.endpoint, keys: j.keys }).catch(function (err) {
          return sub.unsubscribe().then(function () { throw err; });
        });
      });
    }).catch(function (err) {
      console.error("push: subscribe failed", err);
      if (err && err.name === "SecurityError") reportBlocked();
    });
  }

  function autoActivate(reg) {
    if (!("PushManager" in window) || !("Notification" in window) || Notification.permission === "denied") return;
    return reg.pushManager.getSubscription().then(function (sub) {
      if (sub) return;
      if (Notification.permission === "granted") {
        subscribe(reg);
        return;
      }
      var asked = false;
      var onGesture = function () {
        if (asked) return;
        asked = true;
        document.removeEventListener("click", onGesture, true);
        document.removeEventListener("keydown", onGesture, true);
        subscribe(reg);
      };
      document.addEventListener("click", onGesture, true);
      document.addEventListener("keydown", onGesture, true);
    });
  }

  function onMessage(event) {
    var msg = event.data || {};
    if (msg.type !== "notifykit-push") return;
    if (msg.kind === "session_ended") {
      if (window.uiReauth) window.uiReauth.open();
      else window.location.reload();
      return;
    }
    if (msg.kind) return;
    window.dispatchEvent(new Event("notifykit:refresh"));
    if (window.showFlash && document.visibilityState === "visible") {
      window.showFlash("info", msg.title || "", msg.body || "");
    }
  }

  function callShell(action) {
    return window.NativeShell.call("push", action, {}).then(function (res) {
      if (!res || res.ok === false) {
        var err = new Error("shell push " + action + " failed");
        err.code = res && res.error;
        throw err;
      }
      return res.result || {};
    });
  }

  function syncNative() {
    try {
      if (sessionStorage.getItem("native-push-synced")) return Promise.resolve();
    } catch (err) {
      console.warn("push: sessionStorage unavailable", err);
    }
    return callShell("state").then(function (state) {
      return state.registered ? state : callShell("register");
    }).then(function (reg) {
      return post("/device", { endpoint: reg.endpoint, keys: { p256dh: reg.p256dh, auth: reg.auth } });
    }).then(function () {
      return callShell("ack");
    }).then(function () {
      try {
        sessionStorage.setItem("native-push-synced", "1");
      } catch (err) {
        console.warn("push: sessionStorage unavailable", err);
      }
    }).catch(function (err) {
      console.error("push: native registration failed", err);
    });
  }

  function installShellTest(path, field) {
    window.shellPushTest = function () {
      var form = new URLSearchParams();
      form.set(field, "push");
      form.set("csrf_token", csrfToken());
      return fetch(path, {
        method: "POST",
        credentials: "same-origin",
        headers: { "X-CSRF-Token": csrfToken(), "Accept": "application/json", "X-Requested-With": "XMLHttpRequest" },
        body: form
      }).then(function (r) {
        return r.json().then(function (j) { return !!(j && j.ok); });
      }).catch(function (err) {
        console.error("push: test request failed", err);
        return false;
      }).then(function (ok) {
        return window.NativeShell.call("push", "tested", { ok: ok });
      }).catch(function (err) {
        console.error("push: test result not delivered", err);
      });
    };
  }

  function boot() {
    if (window.NativeShell && typeof window.NativeShell.call === "function") {
      var test = attr("data-push-native-test", "");
      if (test) installShellTest(test, attr("data-push-native-field", "channel"));
      if (inScope()) syncNative();
      return;
    }
    if (!("serviceWorker" in navigator)) return;
    var scoped = inScope();
    if (!scoped && attr("data-push-register-all", null) === null) return;
    if (scoped) navigator.serviceWorker.addEventListener("message", onMessage);
    register().then(function (reg) {
      if (reg && scoped) return autoActivate(reg);
    }).catch(function (err) { console.error("push: activation failed", err); });
  }

  if (document.readyState === "loading") document.addEventListener("DOMContentLoaded", boot); else boot();
})();
