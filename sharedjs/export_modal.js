(function () {
  "use strict";

  function formatOf(form) {
    var el = form.querySelector("input[data-export-format]:checked") || form.querySelector("[data-export-format]");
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
    form.querySelectorAll("[data-export-format]").forEach(function (el) {
      el.addEventListener("change", function () { syncTarget(form); });
    });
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
  document.addEventListener("ui:page", init);
})();
