// Calendar reminders.
//
// The calendar page renders pending alarms as a hidden list of
// <li data-at data-title data-description> elements. This script asks for
// notification permission through an "Enable reminders" control, then hands the
// list to the service worker, which schedules it and raises the notification —
// so a reminder can fire with no tab open (best-effort; the worker may be
// suspended, which the release notes record). Without a controlling worker it
// falls back to open-tab timers, so reminders still work where workers are
// unavailable.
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

  // currentAlarms reads the server-rendered pending list into the plain objects
  // the worker schedules and shows.
  function currentAlarms(box) {
    var items = box.querySelectorAll("[data-reminders-list] [data-at]");
    var alarms = [];
    for (var i = 0; i < items.length; i++) {
      alarms.push({
        at: items[i].getAttribute("data-at"),
        title: items[i].getAttribute("data-title") || "",
        description: items[i].getAttribute("data-description") || "",
      });
    }
    return alarms;
  }

  function controller() {
    return navigator.serviceWorker && navigator.serviceWorker.controller;
  }

  // fireInPage is the no-worker fallback: an open-tab timer raising the
  // notification directly.
  function fireInPage(alarm) {
    if (Notification.permission !== "granted") return;
    new Notification(alarm.title || "Reminder", { body: alarm.description || "" });
  }

  // schedule hands the alarms to the worker when one controls the page, so they
  // fire in the background; otherwise it schedules open-tab timers.
  function schedule(box) {
    clearTimers();
    var alarms = currentAlarms(box);
    var worker = controller();
    if (worker) {
      worker.postMessage({ type: "schedule-alarms", alarms: alarms });
      return;
    }
    var now = Date.now();
    for (var i = 0; i < alarms.length; i++) {
      var delay = Date.parse(alarms[i].at) - now;
      if (!Number.isFinite(delay) || delay < 0) continue;
      timers.push(setTimeout(fireInPage, delay, alarms[i]));
    }
  }

  // A worker that restarted (or woke for a periodic sync) has no schedule and
  // asks the page to re-post it.
  function onWorkerMessage(event) {
    var data = event.data || {};
    if (data.type !== "request-alarms") return;
    var box = container();
    var worker = controller();
    if (box && worker && box.dataset.state === "granted") {
      worker.postMessage({ type: "schedule-alarms", alarms: currentAlarms(box) });
    }
  }

  // Periodic background sync lets the worker refresh its own schedule; it is
  // optional and its interval is a floor set by the browser.
  function registerPeriodicSync() {
    if (!("serviceWorker" in navigator) || !navigator.serviceWorker.ready) return;
    navigator.serviceWorker.ready.then(function (registration) {
      if (!("periodicSync" in registration)) return;
      registration.periodicSync
        .register("webmail-alarms", { minInterval: 60 * 60 * 1000 })
        .catch(function () {
          // A refused registration is fine; the schedule still refreshes on load.
        });
    });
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

  if ("serviceWorker" in navigator) {
    navigator.serviceWorker.addEventListener("message", onWorkerMessage);
  }
  registerPeriodicSync();

  if (container()) refresh();
  else document.addEventListener("DOMContentLoaded", refresh);
  document.body.addEventListener("htmx:after:swap", refresh);
})();
