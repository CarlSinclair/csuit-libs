(function () {
  "use strict";

  function bindPicker(input) {
    if (input.dataset.countryBound === "1") return;
    var target = document.getElementById(input.getAttribute("data-code-target"));
    var list = document.getElementById(input.getAttribute("list"));
    if (!target || !list) return;
    input.dataset.countryBound = "1";

    function resolve() {
      var typed = input.value.trim().toLowerCase();
      var code = "";
      Array.prototype.some.call(list.options, function (o) {
        if (o.value.toLowerCase() === typed) {
          code = o.getAttribute("data-code");
          return true;
        }
        return false;
      });
      target.value = code;
      input.setCustomValidity(typed && !code ? input.getAttribute("data-invalid") || "!" : "");
    }

    var held = "";
    input.addEventListener("focus", function () {
      if (input.value) {
        held = input.value;
        input.value = "";
      }
    });
    input.addEventListener("blur", function () {
      if (!input.value && held) input.value = held;
      held = "";
      resolve();
    });
    input.addEventListener("input", function () {
      held = "";
      resolve();
    });
    input.addEventListener("change", resolve);
  }

  function bindAll() {
    Array.prototype.forEach.call(document.querySelectorAll("input.country-select[data-code-target]"), bindPicker);
  }

  if (document.readyState === "loading") {
    document.addEventListener("DOMContentLoaded", bindAll);
  } else {
    bindAll();
  }
  document.addEventListener("ui:page", bindAll);
})();
