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
    var shut = e.target.closest && e.target.closest(".modal.js-open .modal-close-overlay, .modal.js-open .close-x");
    if (shut) {
      e.preventDefault();
      shut.closest(".modal").classList.remove("js-open");
      return;
    }
    var back = e.target.closest && e.target.closest(".modal a[href='#']");
    if (back) {
      var sx = window.scrollX, sy = window.scrollY;
      setTimeout(function () { window.scrollTo(sx, sy); }, 0);
    }
    var btn = e.target.closest && e.target.closest("[data-copy-from]");
    if (btn) copy(btn);
  });
})();
