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

  // The worker keeps rendered mail in a cache; that cache must not outlive the
  // session, or the next user on this browser profile could be served the
  // previous user's pages. Logout is an htmx POST, so the browser never
  // navigates anywhere the worker could notice — signal it directly.
  function signalSessionEnd() {
    if (navigator.serviceWorker && navigator.serviceWorker.controller) {
      navigator.serviceWorker.controller.postMessage({ type: "session-ended" });
    }
  }

  function isLogoutForm(form) {
    if (!form || !form.getAttribute) {
      return false;
    }
    return form.getAttribute("action") === "/logout" || form.getAttribute("hx-post") === "/logout";
  }

  function onLogoutSubmit(event) {
    if (isLogoutForm(event.target)) {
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
    document.addEventListener("submit", onLogoutSubmit, true);
  }

  if (document.readyState === "loading") {
    document.addEventListener("DOMContentLoaded", init);
  } else {
    init();
  }
})();
