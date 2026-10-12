// Service worker for the webmail PWA.
//
// Ticket 01 installs and activates it as a passthrough. The app-shell precache,
// the read-only page cache, and the background-alarm schedule land in tickets
// 02 and 03; keeping them separate means the risky part (a worker that sees
// every request) is proven on its own before it starts answering from a cache.
"use strict";

self.addEventListener("install", function (event) {
  // Take over as soon as possible; the shell is self-contained.
  event.waitUntil(self.skipWaiting());
});

self.addEventListener("activate", function (event) {
  event.waitUntil(self.clients.claim());
});
