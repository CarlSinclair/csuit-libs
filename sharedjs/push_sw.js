(function () {
  var defaults = self.pushDefaults || {};
  var icon = defaults.icon || "/static/icon.png";

  self.addEventListener("push", function (event) {
    var data = {};
    if (event.data) {
      try {
        data = event.data.json();
      } catch (err) {
        data = { body: event.data.text() };
      }
    }
    var title = data.title || defaults.title || self.registration.scope;
    var body = data.body || "";
    var kind = data.kind || "";
    var link = data.link || "/";
    event.waitUntil(
      self.clients.matchAll({ type: "window", includeUncontrolled: true }).then(function (list) {
        list.forEach(function (c) {
          c.postMessage({ type: "notifykit-push", title: title, body: body, link: link, kind: kind });
          c.postMessage({ type: "notifykit-badge", unreadCount: data.unread_count });
        });
        if (kind || list.some(function (c) { return c.visibilityState === "visible"; })) return;
        return self.registration.showNotification(title, { body: body, icon: icon, badge: icon, data: { link: link } });
      })
    );
  });

  self.addEventListener("notificationclick", function (event) {
    event.notification.close();
    var link = (event.notification.data && event.notification.data.link) || "/";
    event.waitUntil(
      self.clients.matchAll({ type: "window", includeUncontrolled: true }).then(function (list) {
        for (var i = 0; i < list.length; i++) {
          if ("focus" in list[i]) {
            var client = list[i];
            return client.focus().then(function () {
              if ("navigate" in client) {
                return client.navigate(link).catch(function (err) { console.error("sw: navigate failed", link, err); });
              }
            });
          }
        }
        return self.clients.openWindow(link);
      })
    );
  });
})();
