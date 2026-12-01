(function () {
  var btn = document.querySelector("[data-acct-telegram]");
  var status = document.querySelector("[data-acct-telegram-status]");
  if (!btn) return;
  var timer = null;
  function show(msg) {
    if (!status) return;
    status.textContent = msg;
    status.hidden = false;
  }
  function stop() {
    if (timer) {
      clearInterval(timer);
      timer = null;
    }
    btn.disabled = false;
  }
  function poll(token, secret) {
    var tries = 0;
    var busy = false;
    timer = setInterval(function () {
      if (busy) return;
      tries++;
      if (tries > 100) {
        stop();
        show(btn.getAttribute("data-msg-expired"));
        return;
      }
      busy = true;
      fetch(btn.getAttribute("data-poll") + "?t=" + encodeURIComponent(token), {
        credentials: "same-origin",
        cache: "no-store",
        headers: { "X-Login-Secret": secret }
      }).then(function (r) {
        if (r.redirected) {
          stop();
          window.location.href = r.url;
          return null;
        }
        return r.json();
      }).then(function (j) {
        if (!j) return;
        if (j.status === "approved" && j.next) {
          stop();
          window.location.href = j.next;
        } else if (j.status === "rejected") {
          stop();
          show(btn.getAttribute("data-msg-denied"));
        } else if (j.status === "expired") {
          stop();
          show(btn.getAttribute("data-msg-expired"));
        }
      }).catch(function () {}).then(function () {
        busy = false;
      });
    }, 2500);
  }
  btn.addEventListener("click", function () {
    stop();
    btn.disabled = true;
    show(btn.getAttribute("data-msg-waiting"));
    fetch(btn.getAttribute("data-start"), {
      method: "POST",
      credentials: "same-origin",
      headers: { "Content-Type": "application/json" },
      body: "{}"
    }).then(function (r) {
      return r.json().then(function (b) {
        return { ok: r.ok, body: b };
      });
    }).then(function (res) {
      if (!res.ok || !res.body.token) throw new Error("start");
      window.open(res.body.web, "_blank", "noopener");
      poll(res.body.token, res.body.secret);
    }).catch(function () {
      stop();
      show(btn.getAttribute("data-msg-error"));
    });
  });
})();
