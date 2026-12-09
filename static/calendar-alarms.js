// Calendar reminders.
//
// Two independent roles, because they no longer live on the same page since
// v1.3:
//
//   - the consent control ([data-reminders-enable] with its state line,
//     [data-reminders-state]) is a settings row. It asks for notification
//     permission and reports what the browser decided.
//   - the scheduling container ([data-reminders], holding the pending
//     [data-reminders-list] of <li data-at data-title data-description>) is the
//     calendar page. It hands the list to the service worker, which schedules
//     it and raises the notification — so a reminder can fire with no tab open
//     (best-effort; the worker may be suspended, which the release notes
//     record). Without a controlling worker it falls back to open-tab timers,
//     so reminders still work where workers are unavailable.
//
// Either half may be absent: the settings page has no alarms to schedule, and
// the calendar has no consent control. Both are found independently, and the
// scheduler never posts an empty schedule — that would cancel the calendar's
// real one.
//
// It re-reads and reschedules after an htmx swap, cancelling stale timers, and
// degrades silently when Notification is unsupported or permission is denied.
(function () {
  "use strict";

  var timers = [];

  // The sentence the settings row shows for each permission state, in the
  // user's terms rather than the Permissions API's.
  var consentText = {
    granted: "Reminders are on.",
    denied: "Notifications are blocked for this site. Allow them in your browser's site settings to get reminders.",
    unsupported: "This browser cannot show notifications.",
    default: "Reminders are off.",
  };

  function container() {
    return document.querySelector("[data-reminders]");
  }

  function enableButton() {
    return document.querySelector("[data-reminders-enable]");
  }

  function stateLine() {
    return document.querySelector("[data-reminders-state]");
  }

  function clearTimers() {
    for (var i = 0; i < timers.length; i++) {
      clearTimeout(timers[i]);
    }
    timers = [];
  }

  // reflectConsent paints the permission state into the settings row: a plain
  // sentence in the state line, and the button only while the choice is still
  // open. The click handler is attached once per element and again after an
  // htmx swap replaces the section.
  function reflectConsent(state) {
    var button = enableButton();
    if (button) {
      button.hidden = state !== "default";
      if (button.dataset.remindersWired !== "1") {
        button.dataset.remindersWired = "1";
        button.addEventListener("click", function () {
          Notification.requestPermission().then(refresh);
        });
      }
    }
    var line = stateLine();
    if (line) {
      line.hidden = false;
      line.textContent = consentText[state] || consentText.default;
    }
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
  // fire in the background; otherwise it schedules open-tab timers. A page with
  // no pending list — every page but the calendar — posts nothing. The
  // container stays as the server rendered it (hidden): its only child is the
  // permanently hidden list, so revealing it would show nothing.
  function schedule() {
    clearTimers();
    var box = container();
    if (!box) return;
    var alarms = currentAlarms(box);
    if (!alarms.length) return;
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
  // asks the page to re-post it, so it gets the same guards as a fresh load.
  function repostSchedule() {
    var box = container();
    var worker = controller();
    if (!box || !worker) return;
    permissionState().then(function (state) {
      if (state !== "granted") return;
      var alarms = currentAlarms(box);
      if (!alarms.length) return;
      worker.postMessage({ type: "schedule-alarms", alarms: alarms });
    });
  }

  function onWorkerMessage(event) {
    var data = event.data || {};
    if (data.type !== "request-alarms") return;
    repostSchedule();
  }

  // Periodic background sync lets the worker refresh its own schedule; it is
  // optional and its interval is a floor set by the browser.
  function registerPeriodicSync() {
    if (!("serviceWorker" in navigator) || !navigator.serviceWorker.ready) return;
    navigator.serviceWorker.ready.then(function (registration) {
      if (!("periodicSync" in registration)) return;
      registration.periodicSync
        .register("squaresphere-alarms", { minInterval: 60 * 60 * 1000 })
        .catch(function () {
          // A refused registration is fine; the schedule still refreshes on load.
        });
    });
  }

  function refresh() {
    permissionState().then(function (state) {
      reflectConsent(state);
      if (state === "granted") {
        schedule();
        return;
      }
      clearTimers();
    });
  }

  if ("serviceWorker" in navigator) {
    navigator.serviceWorker.addEventListener("message", onWorkerMessage);
  }
  registerPeriodicSync();

  // The script is deferred, so the document is parsed and both halves can be
  // looked up now; the swap listener redoes the work when htmx replaces either.
  refresh();
  document.body.addEventListener("htmx:after:swap", refresh);
})();
