(function () {
  "use strict";

  if (window.csuitTour) return;

  var node = document.getElementById("tour-data");
  var cfg = null;
  if (node) {
    try {
      cfg = JSON.parse(node.textContent);
    } catch (e) {
      console.error("tour: invalid tour data", e);
    }
  }

  var posSheet = new CSSStyleSheet();
  document.adoptedStyleSheets = [...document.adoptedStyleSheets, posSheet];

  var endpoint = (cfg && cfg.endpoint) || document.body.getAttribute("data-tour-endpoint") || "";
  var labels = (cfg && cfg.labels) || {};
  var errorText = document.body.getAttribute("data-tour-error") || "";

  var root = null;
  var popover = null;
  var queue = cfg && cfg.queue ? cfg.queue.slice() : [];
  var tour = null;
  var steps = [];
  var index = 0;
  var returnFocus = null;

  function csrfToken() {
    var meta = document.querySelector('meta[name="csrf-token"]');
    return meta ? meta.getAttribute("content") : "";
  }

  function post(params) {
    var body = new URLSearchParams(params);
    return fetch(endpoint, {
      method: "POST",
      credentials: "same-origin",
      headers: {
        "Content-Type": "application/x-www-form-urlencoded",
        "X-CSRF-Token": csrfToken(),
        "Accept": "application/json"
      },
      body: body
    }).then(function (res) {
      if (!res.ok) throw new Error("tour endpoint returned " + res.status);
      return res;
    });
  }

  function teardown() {
    document.removeEventListener("keydown", onKey, true);
    window.removeEventListener("resize", reposition);
    window.removeEventListener("scroll", reposition, true);
    if (root && root.parentNode) root.parentNode.removeChild(root);
    root = null;
    popover = null;
    posSheet.replaceSync("");
    if (returnFocus && returnFocus.focus) returnFocus.focus();
    returnFocus = null;
  }

  function markDone(bit) {
    return post({ action: "done", bit: String(bit) }).catch(function (err) {
      console.error("tour: could not save progress for bit " + bit, err);
    });
  }

  function targetFor(step) {
    var sel = step.nav ? '[data-tour-nav="' + step.nav + '"]' : step.sel;
    if (!sel) return null;
    try {
      return document.querySelector(sel);
    } catch (e) {
      console.error("tour: bad selector " + sel, e);
      return null;
    }
  }

  function fixtureFor(step) {
    if (!step.fixture) return null;
    var tpl = document.getElementById("tour-fixture-" + step.fixture);
    return tpl && tpl.content ? tpl.content.cloneNode(true) : null;
  }

  function visible(el) {
    if (!el) return false;
    var r = el.getBoundingClientRect();
    return r.width > 0 && r.height > 0;
  }

  function usable(list) {
    return list.filter(function (s) {
      return targetFor(s) || fixtureFor(s) || (!s.nav && !s.sel);
    });
  }

  function el(tag, cls, text) {
    var n = document.createElement(tag);
    if (cls) n.className = cls;
    if (text) n.textContent = text;
    return n;
  }

  function button(text, cls, handler) {
    var b = el("button", cls, text);
    b.type = "button";
    b.addEventListener("click", handler);
    return b;
  }

  function mount() {
    teardown();
    returnFocus = document.activeElement;
    root = el("div", "cst-root");
    var backdrop = el("div", "cst-backdrop");
    backdrop.appendChild(el("div", "cst-highlight"));
    root.appendChild(backdrop);
    popover = el("div", "cst-popover");
    popover.setAttribute("role", "dialog");
    popover.setAttribute("aria-modal", "true");
    root.appendChild(popover);
    document.body.appendChild(root);
    document.addEventListener("keydown", onKey, true);
    window.addEventListener("resize", reposition);
    window.addEventListener("scroll", reposition, true);
  }

  function render() {
    var step = steps[index];
    if (!step) {
      finish(false);
      return;
    }
    if (!root) mount();

    popover.textContent = "";
    var progress = (labels.progress || "{i} / {n}")
      .replace("{i}", String(index + 1))
      .replace("{n}", String(steps.length));
    popover.appendChild(el("div", "cst-progress", progress));
    var title = el("h3", "cst-title", step.title);
    title.id = "cst-title";
    popover.setAttribute("aria-labelledby", "cst-title");
    popover.appendChild(title);
    if (step.body) popover.appendChild(el("p", "cst-body", step.body));

    if (step.term) {
      var term = el("div", "cst-term");
      term.appendChild(el("strong", "", step.term));
      term.appendChild(el("span", "", step.termBody || ""));
      popover.appendChild(term);
    }

    var target = targetFor(step);
    var shown = visible(target) ? target : null;
    var fixture = shown ? null : fixtureFor(step);
    if (fixture) {
      var holder = el("div", "cst-fixture");
      holder.appendChild(fixture);
      popover.appendChild(holder);
    }

    var actions = el("div", "cst-actions");
    actions.appendChild(button(labels.skip || "Skip", "cst-btn cst-btn-ghost", function () { finish(true); }));
    actions.appendChild(el("span", "cst-spacer"));
    if (index > 0) actions.appendChild(button(labels.back || "Back", "cst-btn", function () { go(index - 1); }));
    var last = index === steps.length - 1;
    var nextBtn = button(last ? (labels.done || "Done") : (labels.next || "Next"), "cst-btn cst-btn-primary", function () {
      if (last) finish(false);
      else go(index + 1);
    });
    actions.appendChild(nextBtn);
    popover.appendChild(actions);

    root.classList.toggle("cst-centered", !shown);
    if (shown) {
      var html = document.documentElement;
      html.classList.add("cst-scroll-auto");
      try { shown.scrollIntoView({ block: "center", behavior: "auto" }); } catch (e) {}
      html.classList.remove("cst-scroll-auto");
    }
    requestAnimationFrame(function () {
      reposition();
      nextBtn.focus();
    });
  }

  function reposition() {
    if (!root || !popover) return;
    var step = steps[index];
    var target = step ? targetFor(step) : null;
    if (!visible(target)) {
      root.classList.add("cst-centered");
      posSheet.replaceSync("");
      return;
    }
    root.classList.remove("cst-centered");
    var r = target.getBoundingClientRect();
    var pad = 6;
    var vw = window.innerWidth;
    var vh = window.innerHeight;
    var pw = popover.offsetWidth;
    var ph = popover.offsetHeight;
    var below = r.bottom + pad + 12 + ph <= vh;
    var top = below ? r.bottom + pad + 12 : Math.max(8, r.top - pad - 12 - ph);
    var left = Math.min(Math.max(8, r.left), Math.max(8, vw - pw - 8));
    var sideRoom = r.right + 12 + pw <= vw && r.height > vh * 0.5;
    if (sideRoom) {
      top = Math.min(Math.max(8, r.top), Math.max(8, vh - ph - 8));
      left = r.right + 12;
    }
    posSheet.replaceSync(
      ".cst-highlight.cst-highlight{top:" + (r.top - pad) + "px;left:" + (r.left - pad) +
      "px;width:" + (r.width + pad * 2) + "px;height:" + (r.height + pad * 2) + "px}" +
      ".cst-popover.cst-popover{top:" + top + "px;left:" + left + "px}"
    );
  }

  function go(i) {
    index = i;
    render();
  }

  function onKey(e) {
    if (!root) return;
    if (e.key === "Escape") {
      e.preventDefault();
      finish(true);
    } else if (e.key === "ArrowRight" && index < steps.length - 1) {
      e.preventDefault();
      go(index + 1);
    } else if (e.key === "ArrowLeft" && index > 0) {
      e.preventDefault();
      go(index - 1);
    }
  }

  function finish(skipped) {
    var bit = tour ? tour.bit : null;
    teardown();
    if (typeof window.closeModal === "function") window.closeModal();
    var saved = bit === null ? Promise.resolve() : markDone(bit);
    if (skipped) {
      queue = [];
      return;
    }
    saved.then(nextTour);
  }

  function nextTour() {
    tour = queue.shift() || null;
    if (!tour) return;
    steps = usable(tour.steps);
    index = 0;
    if (steps.length === 0) {
      markDone(tour.bit).then(nextTour);
      return;
    }
    render();
  }

  function showError() {
    if (!errorText) return;
    steps = [{ title: errorText, body: "" }];
    tour = null;
    index = 0;
    labels = Object.assign({}, labels, { skip: labels.done || "OK" });
    render();
  }

  function replay(bit) {
    if (!endpoint) {
      console.error("tour: replay requested but no endpoint is configured");
      showError();
      return;
    }
    post({ action: "replay", bit: String(bit) }).then(function () {
      window.location.reload();
    }).catch(function (err) {
      console.error("tour: replay failed for " + bit, err);
      showError();
    });
  }

  window.csuitTour = { replay: replay };

  document.addEventListener("click", function (e) {
    var trigger = e.target.closest ? e.target.closest("[data-tour-replay]") : null;
    if (!trigger) return;
    e.preventDefault();
    replay(trigger.getAttribute("data-tour-replay"));
  });

  document.addEventListener("change", function (e) {
    var box = e.target;
    if (!box || !box.matches || !box.matches("input[data-tour-toggle]")) return;
    var wanted = box.checked;
    post({ action: "toggle", enabled: wanted ? "1" : "" }).catch(function (err) {
      console.error("tour: toggle failed", err);
      box.checked = !wanted;
      showError();
    });
  });

  function start() {
    if (queue.length) nextTour();
  }

  function startLater() {
    window.setTimeout(start, 500);
  }

  if (document.readyState === "complete") {
    startLater();
  } else {
    window.addEventListener("load", startLater);
  }
})();
