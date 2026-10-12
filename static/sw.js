// Service worker for the webmail PWA.
//
// Strategy (see .scratch/webmail-v0.6/spec.md decision 3):
//   * precached shell/static assets -> cache-first
//   * same-origin navigations      -> network-first, cache fallback
//   * htmx fragment requests       -> stale-while-revalidate
//   * everything else, and every non-GET -> network only, never cached
//
// The app is server-rendered, so "offline data" is the rendered pages the user
// has visited: read-only, shown with the offline banner. Mutations are never
// cached or replayed.
"use strict";

// Bump the version to drop every previous shell cache on activate.
const SHELL_CACHE = "webmail-shell-v1";
const SHELL_PREFIX = "webmail-shell-";
const OFFLINE_URL = "/static/offline.html";

// The shell: everything needed to render a cached page offline. Every entry is
// public, so precaching works before the user signs in.
const SHELL_ASSETS = [
  "/static/app.css",
  "/static/htmx.min.js",
  "/static/compose.js",
  "/static/message-frame.js",
  "/static/keyboard.js",
  "/static/calendar-alarms.js",
  "/static/pwa.js",
  "/static/icons/icon-192.png",
  "/static/icons/icon-512.png",
  "/static/icons/icon-maskable-512.png",
  "/manifest.webmanifest",
  OFFLINE_URL,
];

// strategyFor picks the fetch strategy for a same-origin GET. It is pure (no
// worker state) so it is easy to reason about and to exercise from a test.
function strategyFor(pathname, mode, isHTMX) {
  if (pathname.startsWith("/static/")) {
    return "cache-first";
  }
  if (isHTMX) {
    return "swr";
  }
  if (mode === "navigate") {
    return "network-first";
  }
  return "network-only";
}

self.addEventListener("install", function (event) {
  event.waitUntil(
    caches
      .open(SHELL_CACHE)
      .then(function (cache) {
        return cache.addAll(SHELL_ASSETS);
      })
      .then(function () {
        return self.skipWaiting();
      })
  );
});

self.addEventListener("activate", function (event) {
  event.waitUntil(
    caches
      .keys()
      .then(function (names) {
        return Promise.all(
          names.map(function (name) {
            if (name !== SHELL_CACHE && name.indexOf(SHELL_PREFIX) === 0) {
              return caches.delete(name);
            }
            return undefined;
          })
        );
      })
      .then(function () {
        return self.clients.claim();
      })
  );
});

self.addEventListener("fetch", function (event) {
  const request = event.request;
  // Mutations and cross-origin requests are never intercepted.
  if (request.method !== "GET") {
    return;
  }
  let url;
  try {
    url = new URL(request.url);
  } catch {
    // A malformed URL is not ours to handle; let the browser deal with it.
    return;
  }
  if (url.origin !== self.location.origin) {
    return;
  }

  switch (strategyFor(url.pathname, request.mode, request.headers.get("HX-Request") === "true")) {
    case "cache-first":
      event.respondWith(cacheFirst(request));
      break;
    case "swr":
      event.respondWith(staleWhileRevalidate(event));
      break;
    case "network-first":
      event.respondWith(networkFirst(request));
      break;
    default:
      // network-only: let the browser handle it.
      break;
  }
});

// cacheFirst serves a precached shell asset and fills the cache on a miss.
async function cacheFirst(request) {
  const cached = await caches.match(request);
  if (cached) {
    return cached;
  }
  const response = await fetch(request);
  await putIfCacheable(request, response);
  return response;
}

// networkFirst prefers a fresh page (a webmail must not show stale mail while
// online) and falls back to the cached copy, then to the offline document.
async function networkFirst(request) {
  try {
    const response = await fetch(request);
    await putIfCacheable(request, response);
    return response;
  } catch {
    const cached = await caches.match(request);
    if (cached) {
      return cached;
    }
    const offline = await caches.match(OFFLINE_URL);
    if (offline) {
      return offline;
    }
    return new Response("Offline", {
      status: 503,
      headers: { "Content-Type": "text/plain; charset=utf-8" },
    });
  }
}

// staleWhileRevalidate answers an htmx fragment from the cache immediately and
// refreshes it in the background, so fragments feel instant and stay fresh.
function staleWhileRevalidate(event) {
  const request = event.request;
  const fresh = fetch(request)
    .then(function (response) {
      return putIfCacheable(request, response).then(function () {
        return response;
      });
    })
    .catch(function () {
      return undefined;
    });
  // Keep the refresh alive after the response has been handed to the page.
  event.waitUntil(fresh);
  return caches.match(request).then(function (cached) {
    return (
      cached ||
      fresh.then(function (response) {
        return response || offlineResponse();
      })
    );
  });
}

// putIfCacheable stores a response unless it is an error, a redirect (an expired
// session bouncing to /login), or explicitly uncacheable.
async function putIfCacheable(request, response) {
  if (!response || !response.ok || response.redirected) {
    return;
  }
  const control = response.headers.get("Cache-Control") || "";
  if (control.indexOf("no-store") !== -1) {
    return;
  }
  const cache = await caches.open(SHELL_CACHE);
  await cache.put(request, response.clone());
}

async function offlineResponse() {
  const offline = await caches.match(OFFLINE_URL);
  if (offline) {
    return offline;
  }
  return new Response("Offline", {
    status: 503,
    headers: { "Content-Type": "text/plain; charset=utf-8" },
  });
}
