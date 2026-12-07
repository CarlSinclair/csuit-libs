(function () {
  function sync(select) {
    var scope = select.closest("form") || document;
    var kind = select.value;
    Array.prototype.forEach.call(scope.querySelectorAll("[data-dest-kind]"), function (el) {
      el.hidden = el.getAttribute("data-dest-kind").split(" ").indexOf(kind) === -1;
    });
  }
  function init() {
    Array.prototype.forEach.call(document.querySelectorAll('select[name="dest_kind"]'), function (select) {
      select.addEventListener("change", function () { sync(select); });
      sync(select);
    });
  }
  if (document.readyState === "loading") document.addEventListener("DOMContentLoaded", init);
  else init();
})();
