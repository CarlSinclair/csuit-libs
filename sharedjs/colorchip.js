(function () {
  "use strict";
  if (window.applyColorChips) return;
  var sheet = new CSSStyleSheet();
  document.adoptedStyleSheets = [...document.adoptedStyleSheets, sheet];
  var known = new Map();
  var re = /^#?([0-9a-fA-F]{6})$/;

  function channel(v) {
    v = v / 255;
    return v <= 0.03928 ? v / 12.92 : Math.pow((v + 0.055) / 1.055, 2.4);
  }

  function textFor(hex) {
    var n = parseInt(hex, 16);
    var r = (n >> 16) & 255, g = (n >> 8) & 255, b = n & 255;
    var lum = 0.2126 * channel(r) + 0.7152 * channel(g) + 0.0722 * channel(b);
    return (1.05 / (lum + 0.05)) >= ((lum + 0.05) / 0.05) ? "#ffffff" : "#111827";
  }

  function classFor(hex) {
    var bg = "#" + hex.toLowerCase();
    var fg = textFor(hex);
    var key = bg + fg;
    var cls = known.get(key);
    if (!cls) {
      cls = "cc-" + known.size;
      sheet.insertRule("." + cls + "." + cls + "{background-color:" + bg + ";border-color:" + bg + ";color:" + fg + "}", sheet.cssRules.length);
      known.set(key, cls);
    }
    return cls;
  }

  window.applyColorChips = function (root) {
    (root || document).querySelectorAll("[data-color]").forEach(function (el) {
      var m = re.exec(el.getAttribute("data-color") || "");
      if (!m) return;
      el.classList.add(classFor(m[1]));
    });
  };

  if (document.readyState === "loading") {
    document.addEventListener("DOMContentLoaded", function () { window.applyColorChips(document); });
  } else {
    window.applyColorChips(document);
  }
})();
