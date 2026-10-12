// Registers the offline service worker.
//
// Deliberately tiny and failure-tolerant: an unsupported browser, a private-mode
// restriction, or a registration error must never break the app or surface as an
// unhandled rejection. Offline support is an enhancement, not a requirement.
(function () {
  "use strict";

  if (!("serviceWorker" in navigator)) {
    return;
  }

  window.addEventListener("load", function () {
    navigator.serviceWorker
      .register("/sw.js", { scope: "/" })
      .catch(function () {
        // Registration is best-effort; the app works without it.
      });
  });
})();
