(function () {
  var select = null;

  function current() {
    if (!select || !document.contains(select)) select = document.getElementById("stay_select");
    return select ? select.value : "";
  }

  var nativeFetch = window.fetch;
  if (nativeFetch) {
    window.fetch = function (input, init) {
      var key = current();
      if (!key) return nativeFetch.call(this, input, init);
      var url = typeof input === "string" ? input : input && input.url ? input.url : "";
      var a = document.createElement("a");
      a.href = url;
      if (a.host !== window.location.host) return nativeFetch.call(this, input, init);
      var opts = init ? Object.assign({}, init) : {};
      var headers = new Headers(opts.headers || (input && input.headers) || {});
      if (!headers.has("X-Stay")) headers.set("X-Stay", key);
      opts.headers = headers;
      return nativeFetch.call(this, input, opts);
    };
  }

  document.addEventListener(
    "submit",
    function (e) {
      var form = e.target;
      var key = current();
      if (!key || !form || form.method.toLowerCase() !== "post" || form.elements.stay) return;
      var field = document.createElement("input");
      field.type = "hidden";
      field.name = "stay";
      field.value = key;
      form.appendChild(field);
    },
    true
  );

  document.addEventListener(
    "click",
    function (e) {
      var link = e.target.closest ? e.target.closest("a[data-stay-link]") : null;
      var key = current();
      if (!link || !key) return;
      var url = new URL(link.href, window.location.href);
      url.searchParams.set("stay", key);
      link.href = url.toString();
    },
    true
  );
})();
