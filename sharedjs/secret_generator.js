(function () {
  var ALPHABET = "ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnopqrstuvwxyz23456789";
  function generate(length) {
    if (!window.crypto || !window.crypto.getRandomValues) return "";
    var limit = 256 - (256 % ALPHABET.length);
    var out = "";
    while (out.length < length) {
      var buf = new Uint8Array(length * 2);
      window.crypto.getRandomValues(buf);
      for (var i = 0; i < buf.length && out.length < length; i++) {
        if (buf[i] < limit) out += ALPHABET.charAt(buf[i] % ALPHABET.length);
      }
    }
    return out;
  }
  document.addEventListener("click", function (e) {
    var btn = e.target.closest && e.target.closest("[data-generate-secret]");
    if (!btn) return;
    e.preventDefault();
    var input = document.getElementById(btn.getAttribute("data-generate-secret"));
    if (!input) return;
    var value = generate(parseInt(btn.getAttribute("data-length") || "32", 10));
    if (!value) {
      window.alert(btn.getAttribute("data-error") || "");
      return;
    }
    input.type = "text";
    input.value = value;
    input.classList.remove("secret-masked");
    input.dispatchEvent(new Event("input", { bubbles: true }));
    input.dispatchEvent(new Event("change", { bubbles: true }));
    input.focus();
    input.select();
    if (navigator.clipboard && navigator.clipboard.writeText) {
      navigator.clipboard.writeText(value).catch(function () {});
    }
  });
})();
