// Service worker registration, the offline banner, and the session-end signal.
//
// Deliberately tiny and failure-tolerant: an unsupported browser, a private-mode
// restriction, or a registration error must never break the app or surface as an
// unhandled rejection. Offline support is an enhancement, not a requirement.
(function () {
  "use strict";

  function register() {
    if (!("serviceWorker" in navigator)) {
      return;
    }
    navigator.serviceWorker.register("/sw.js", { scope: "/" }).catch(function () {
      // Registration is best-effort; the app works without it.
    });
  }

  // The worker caches public assets only, never a rendered page, so there is no
  // page cache to age out. The signal still matters: it drops caches an older
  // version filled with rendered mail, and it clears the reminder schedule.
  // Logout and sign-in are htmx POSTs the worker never sees as a navigation, so
  // the page says so directly, at every session boundary.
  function signalSessionEnd() {
    if (navigator.serviceWorker && navigator.serviceWorker.controller) {
      navigator.serviceWorker.controller.postMessage({ type: "session-ended" });
    }
  }

  function isSessionBoundary(form) {
    if (!form || !form.getAttribute) {
      return false;
    }
    var target = form.getAttribute("action") || form.getAttribute("hx-post");
    return target === "/logout" || target === "/login";
  }

  function onSessionBoundarySubmit(event) {
    if (isSessionBoundary(event.target)) {
      signalSessionEnd();
    }
  }

  // A sign-in form on screen is proof a session ended: the server bounced the
  // request to /login, or the user signed out. Nothing authenticated may stay in
  // Cache Storage past that point, so tell the worker as soon as the form
  // appears — including when htmx swaps it in without a navigation.
  function signalIfLoginFormShown() {
    if (document.querySelector('form[action="/login"]')) {
      signalSessionEnd();
    }
  }

  // The banner tells the user that a cached page is not live data.
  function updateBanner() {
    var banner = document.getElementById("offline-banner");
    if (!banner) {
      banner = document.createElement("div");
      banner.id = "offline-banner";
      banner.className = "offline-banner";
      banner.setAttribute("role", "status");
      banner.textContent = "You are offline. Showing saved pages.";
      document.body.appendChild(banner);
    }
    banner.hidden = navigator.onLine;
  }

  function init() {
    register();
    updateBanner();
    window.addEventListener("online", updateBanner);
    window.addEventListener("offline", updateBanner);
    // Capture phase, so the purge is queued before htmx sends the request.
    document.addEventListener("submit", onSessionBoundarySubmit, true);
    signalIfLoginFormShown();
    document.addEventListener("htmx:afterSwap", signalIfLoginFormShown);
  }

  if (document.readyState === "loading") {
    document.addEventListener("DOMContentLoaded", init);
  } else {
    init();
  }
})();
