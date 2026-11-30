(function () {
  "use strict";

  function formatOf(form) {
    var el = form.querySelector("[data-export-format]");
    return el ? String(el.value || "") : "";
  }

  function syncTarget(form) {
    if (formatOf(form) === "pdf") {
      form.target = "_blank";
      form.rel = "noopener noreferrer";
    } else {
      form.removeAttribute("target");
      form.removeAttribute("rel");
    }
  }

  function bind(form) {
    if (form.dataset.exportBound) return;
    form.dataset.exportBound = "1";
    syncTarget(form);
    var sel = form.querySelector("select[data-export-format]");
    if (sel) sel.addEventListener("change", function () { syncTarget(form); });
    form.addEventListener("submit", function () {
      syncTarget(form);
      setTimeout(function () { window.location.hash = ""; }, 200);
    });
  }

  function init() {
    document.querySelectorAll("form[data-export-form]").forEach(bind);
  }

  if (document.readyState === "loading") document.addEventListener("DOMContentLoaded", init);
  else init();
  document.addEventListener("cshop:page", init);
})();
