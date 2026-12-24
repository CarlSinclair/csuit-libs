(function () {
  if (window.csLocalTime) return;
  window.csLocalTime = { version: 1 };
  var absolute = null;
  var relative = null;
  function build(lang) {
    var zone = document.documentElement.getAttribute("data-tz") || undefined;
    var base = { month: "short", day: "numeric", hour: "numeric", minute: "2-digit" };
    if (zone) base.timeZone = zone;
    var short = new Intl.DateTimeFormat(lang, base);
    var long = new Intl.DateTimeFormat(lang, Object.assign({ year: "numeric" }, base));
    var year = new Intl.DateTimeFormat("en-US", { year: "numeric", timeZone: zone });
    return {
      format: function (date) {
        return (year.format(date) === year.format(new Date()) ? short : long).format(date);
      }
    };
  }
  function formats() {
    if (absolute) return;
    var lang = navigator.language || undefined;
    try {
      absolute = build(lang);
      relative = new Intl.RelativeTimeFormat(lang, { numeric: "auto" });
    } catch (e) {
      absolute = build(undefined);
      relative = new Intl.RelativeTimeFormat(undefined, { numeric: "auto" });
    }
  }
  function human(date) {
    var seconds = Math.round((date.getTime() - Date.now()) / 1000);
    var abs = Math.abs(seconds);
    if (abs < 60) return relative.format(seconds, "second");
    if (abs < 3600) return relative.format(Math.round(seconds / 60), "minute");
    if (abs < 86400) return relative.format(Math.round(seconds / 3600), "hour");
    return absolute.format(date);
  }
  function apply(root) {
    formats();
    var scope = root && root.querySelectorAll ? root : document;
    scope.querySelectorAll("time[data-local-time]:not([data-local-done])").forEach(function (el) {
      var date = new Date(el.getAttribute("datetime"));
      if (isNaN(date.getTime())) return;
      el.textContent = human(date);
      el.title = absolute.format(date);
      el.setAttribute("data-local-done", "1");
    });
  }
  function start() {
    apply(document);
    new MutationObserver(function (list) {
      list.forEach(function (m) {
        m.addedNodes.forEach(function (n) { if (n.nodeType === 1) apply(n); });
      });
    }).observe(document.body, { childList: true, subtree: true });
  }
  if (document.readyState === "loading") document.addEventListener("DOMContentLoaded", start);
  else start();
})();
