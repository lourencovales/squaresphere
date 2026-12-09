// Calendar reminders over Web Push (ticket 6): the settings page's push
// control. The settings-reminders section carries the server-rendered state
// (data-push-enabled, the VAPID public key, the CSRF token); this script
// wires its subscribe button when the browser supports what Web Push needs.
//
// The flow is the standard one: the service worker registration must be
// ready, PushManager.subscribe creates or renews the subscription against the
// VAPID key, and the subscription object POSTs to /push/subscribe with the
// page's CSRF token. Unsubscribing removes the browser-side registration and
// tells the server to drop the row.
(function () {
  "use strict";

  function section() {
    return document.querySelector("[data-push-enabled]");
  }

  function supported() {
    return "serviceWorker" in navigator && "PushManager" in window && "Notification" in window;
  }

  function stateEl() {
    return document.querySelector("[data-push-state]");
  }

  function buttonEl() {
    return document.querySelector("[data-push-subscribe]");
  }

  function say(text) {
    var el = stateEl();
    if (el) {
      el.textContent = text;
      el.hidden = false;
    }
  }

  function csrf() {
    var el = section();
    return el ? el.getAttribute("data-csrf") : "";
  }

  function publicKey() {
    var el = section();
    if (!el) return null;
    var raw = el.getAttribute("data-vapid-public-key");
    if (!raw) return null;
    var padding = "=".repeat((4 - (raw.length % 4)) % 4);
    var decoded = atob((raw + padding).replace(/-/g, "+").replace(/_/g, "/"));
    var bytes = new Uint8Array(decoded.length);
    for (var i = 0; i < decoded.length; i++) bytes[i] = decoded.charCodeAt(i);
    return bytes;
  }

  function ready() {
    return navigator.serviceWorker.ready;
  }

  // currentSubscription returns the existing subscription, or null.
  function currentSubscription() {
    return ready().then(function (reg) {
      return reg.pushManager.getSubscription();
    });
  }

  function send(path, body) {
    return fetch(path, {
      method: "POST",
      headers: { "Content-Type": "application/x-www-form-urlencoded" },
      body: new URLSearchParams(body),
    }).then(function (res) {
      if (!res.ok) throw new Error("push request failed: " + res.status);
      return res;
    });
  }

  function subscribe() {
    var key = publicKey();
    if (!key) {
      say("Push is not configured on this server.");
      return;
    }
    say("Subscribing…");
    return ready()
      .then(function (reg) {
        return reg.pushManager.subscribe({
          userVisibleOnly: true,
          applicationServerKey: key,
        });
      })
      .then(function (sub) {
        var json = sub.toJSON();
        return send("/push/subscribe", {
          csrf_token: csrf(),
          endpoint: json.endpoint,
          keys_p256dh: (json.keys && json.keys.p256dh) || "",
          keys_auth: (json.keys && json.keys.auth) || "",
        });
      })
      .then(function () {
        say("Reminders on this device are enabled.");
      })
      .catch(function (err) {
        say("Could not enable reminders: " + err.message);
      });
  }

  function refresh() {
    if (!supported()) return; // the section renders unhidden only when supported
    currentSubscription().then(function (sub) {
      var button = buttonEl();
      if (!button) return;
      if (sub) {
        button.textContent = "Stop reminders on this device";
        button.dataset.mode = "unsubscribe";
        button.hidden = false;
      } else {
        button.textContent = "Enable reminders on this device";
        button.dataset.mode = "subscribe";
        button.hidden = false;
      }
    });
  }

  function act() {
    var button = buttonEl();
    if (!button) return;
    if (button.dataset.mode === "unsubscribe") {
      currentSubscription()
        .then(function (sub) {
          if (sub) {
            var json = sub.toJSON();
            return send("/push/unsubscribe", {
              csrf_token: csrf(),
              endpoint: json.endpoint,
            }).then(function () {
              return sub.unsubscribe();
            });
          }
        })
        .then(refresh)
        .catch(function (err) {
          say("Could not stop reminders: " + err.message);
        });
      return;
    }
    Notification.requestPermission().then(function (permission) {
      if (permission === "granted") {
        subscribe();
      } else {
        say("Notifications are blocked for this site. Allow them in your browser's site settings.");
      }
    });
  }

  function init() {
    var el = section();
    if (!el || el.getAttribute("data-push-enabled") !== "true") return;
    if (!supported()) {
      say("This browser does not support push reminders.");
      return;
    }
    var button = buttonEl();
    if (button) button.addEventListener("click", act);
    refresh();
  }

  if (document.readyState === "loading") {
    document.addEventListener("DOMContentLoaded", init);
  } else {
    init();
  }
})();
