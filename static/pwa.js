// Service worker registration and the offline banner.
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
  }

  if (document.readyState === "loading") {
    document.addEventListener("DOMContentLoaded", init);
  } else {
    init();
  }
})();
