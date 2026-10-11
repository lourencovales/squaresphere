// Open-tab calendar reminders (ticket 04).
//
// The calendar page renders pending alarms as a hidden list of
// <li data-at data-title data-description> elements. This script asks for
// notification permission through an "Enable reminders" control and schedules
// each alarm with a timer, firing a Notification when it is due. There is no
// background delivery, so reminders fire only while a tab is open.
//
// It re-reads and reschedules after an htmx swap of the calendar pane,
// cancelling stale timers, and degrades silently when Notification is
// unsupported or permission is denied (the container reports the state in its
// data-state attribute and stays hidden).
(function () {
  "use strict";

  var timers = [];

  function container() {
    return document.querySelector("[data-reminders]");
  }

  function clearTimers() {
    for (var i = 0; i < timers.length; i++) {
      clearTimeout(timers[i]);
    }
    timers = [];
  }

  // setState records the reminder state on the container and shows the consent
  // button only when permission has not been decided yet.
  function setState(box, state) {
    box.dataset.state = state;
    var button = box.querySelector("[data-reminders-enable]");
    if (button) button.hidden = state !== "default";
  }

  // permissionState reports the notification permission as the browser sees
  // it. The Permissions API is preferred because some environments (headless
  // Chrome) pin the synchronous Notification.permission getter to "denied"
  // even after the permission is granted; Notification.permission is the
  // fallback. The resolved values are unsupported, granted, denied or default
  // (not yet decided).
  function permissionState() {
    if (!("Notification" in window)) return Promise.resolve("unsupported");
    if (navigator.permissions && navigator.permissions.query) {
      return navigator.permissions.query({ name: "notifications" }).then(
        function (status) { return status.state; },
        function () { return Notification.permission; }
      );
    }
    return Promise.resolve(Notification.permission === "default" ? "default" : Notification.permission);
  }

  function fire(item) {
    if (Notification.permission !== "granted") return;
    new Notification(item.getAttribute("data-title") || "Reminder", {
      body: item.getAttribute("data-description") || "",
    });
  }

  function schedule(box) {
    clearTimers();
    var items = box.querySelectorAll("[data-reminders-list] [data-at]");
    var now = Date.now();
    for (var i = 0; i < items.length; i++) {
      var delay = Date.parse(items[i].getAttribute("data-at")) - now;
      if (!isFinite(delay) || delay < 0) continue;
      timers.push(setTimeout(fire, delay, items[i]));
    }
  }

  function refresh() {
    var box = container();
    if (!box) return;
    box.hidden = false;
    permissionState().then(function (state) {
      if (state === "granted") {
        setState(box, "granted");
        schedule(box);
        return;
      }
      clearTimers();
      setState(box, state === "denied" || state === "unsupported" ? state : "default");
      if (state === "denied" || state === "unsupported") return;
      var button = box.querySelector("[data-reminders-enable]");
      if (button && button.dataset.remindersWired !== "1") {
        button.dataset.remindersWired = "1";
        button.addEventListener("click", function () {
          Notification.requestPermission().then(refresh);
        });
      }
    });
  }

  if (container()) refresh();
  else document.addEventListener("DOMContentLoaded", refresh);
  document.body.addEventListener("htmx:after:swap", refresh);
})();
