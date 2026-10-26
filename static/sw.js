// Service worker for the webmail PWA.
//
// Strategy (see .scratch/webmail-v0.6/spec.md decision 3):
//   * precached shell/static assets -> cache-first
//   * same-origin navigations      -> network-first, cache fallback
//   * everything else, every non-GET, and every htmx fragment -> network only
//
// htmx fragment requests are deliberately NOT intercepted. A fragment is an
// interactive response — a search, a calendar "Next", a validation error — and
// serving one from a cache would show the previous result for every click. The
// browser smoke harness caught exactly that, so only whole pages are cached.
// Offline data is therefore the rendered *pages* the user has visited.
// Mutations are never cached or replayed.
//
// Two caches, because one of them is sensitive. The shell holds only public
// static assets and is shared safely; the page cache holds rendered mail, is
// purged whenever the session ends the worker can see, and is aged out after
// PAGE_CACHE_MAX_AGE_MS, so a server-side expiry with no visible navigation
// cannot leave the previous user's pages servable indefinitely (see purgePages
// and isPageExpired).
"use strict";

// Bump a version to drop the matching previous cache on activate.
const SHELL_CACHE = "webmail-shell-v1";
const PAGES_CACHE = "webmail-pages-v1";
const CACHE_PREFIX = "webmail-";
const OFFLINE_URL = "/static/offline.html";
const LOGIN_PATH = "/login";

// PAGE_CACHE_MAX_AGE_MS bounds how long a rendered page may be served from the
// page cache after it was stored. A service worker cannot read the HttpOnly
// session cookie and cannot verify a session offline, so a session that ends
// server-side — the idle TTL, default 12h (defaultIdleTTL in
// internal/server/auth.go) — with no navigation the worker can observe would
// otherwise leave the previous user's pages servable to the next user of the
// same browser profile. This is a conservative client-side bound aligned to that
// 12h default and deliberately independent of server configuration: past it, a
// cached page is dropped and the offline document is served instead.
const PAGE_CACHE_MAX_AGE_MS = 12 * 60 * 60 * 1000;

// CACHED_AT_HEADER stamps a cached page with the time it was stored. The header
// lives on the cached response only; the live response the page sees is
// untouched.
const CACHED_AT_HEADER = "X-Webmail-Cached-At";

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
// Only static assets and whole-page navigations are intercepted; a dynamic
// fragment or background request is left to the network, so an online user
// never sees a cached answer.
function strategyFor(pathname, mode, isHTMX) {
  if (pathname.startsWith("/static/")) {
    return "cache-first";
  }
  if (isHTMX) {
    return "network-only";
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
            if (name.startsWith(CACHE_PREFIX) && name !== SHELL_CACHE && name !== PAGES_CACHE) {
              return caches.delete(name);
            }
            return undefined;
          })
        );
      })
      .then(function () {
        return self.clients.claim();
      })
      .then(function () {
        // A restarted worker has no schedule; ask any open page for its alarms.
        return requestAlarms();
      })
  );
});

// the page may tell the worker the session has ended (logout), which must drop
// the previous session's rendered pages and its reminders.
self.addEventListener("message", function (event) {
  const data = event.data || {};
  switch (data.type) {
    case "session-ended":
      clearAlarms();
      event.waitUntil(purgePages());
      break;
    case "schedule-alarms":
      scheduleAlarms(data.alarms);
      break;
  }
});

// BEST-EFFORT background reminders. The page hands the worker its pending-alarm
// list; the worker schedules them with timers and raises a notification when one
// is due. A worker can be suspended by the browser between events, so this is
// not a guarantee — the periodic sync below re-asks an open page to refresh the
// schedule, and the release notes record the limitation.
const alarmTimers = new Map();

function clearAlarms() {
  alarmTimers.forEach(function (id) {
    clearTimeout(id);
  });
  alarmTimers.clear();
}

function scheduleAlarms(alarms) {
  clearAlarms();
  const now = Date.now();
  (alarms || []).forEach(function (alarm, index) {
    const delay = Date.parse(alarm.at) - now;
    if (!Number.isFinite(delay) || delay < 0) {
      return;
    }
    const key = String(alarm.at) + "|" + String(alarm.title || "") + "|" + index;
    const id = setTimeout(function () {
      alarmTimers.delete(key);
      self.registration
        .showNotification(alarm.title || "Reminder", {
          body: alarm.description || "",
          // One tag per alarm: a constant tag would make a second due alarm
          // silently replace the first.
          tag: "webmail-alarm-" + key,
          data: { path: "/calendar" },
        })
        .catch(function () {
          // Permission was revoked: nothing to show.
        });
    }, delay);
    alarmTimers.set(key, id);
  });
}

// requestAlarms asks every open page to re-post its pending-alarm list.
//
// On activate this can lose the reply: a just-claimed client may not have
// attached its message listener yet. In practice the page also posts its
// schedule on load and after every htmx swap, so the schedule is never absent
// for long; the periodic sync below covers the rest.
function requestAlarms() {
  return self.clients.matchAll({ type: "window", includeUncontrolled: true }).then(function (clients) {
    clients.forEach(function (client) {
      client.postMessage({ type: "request-alarms" });
    });
  });
}

// periodicsync is registered by the page when the API exists; it lets the worker
// refresh its schedule without a tab doing the work.
self.addEventListener("periodicsync", function (event) {
  event.waitUntil(requestAlarms());
});

// Clicking a reminder focuses the app (or opens the calendar).
self.addEventListener("notificationclick", function (event) {
  event.notification.close();
  const path = (event.notification.data && event.notification.data.path) || "/calendar";
  event.waitUntil(
    self.clients.matchAll({ type: "window", includeUncontrolled: true }).then(function (clients) {
      for (let i = 0; i < clients.length; i++) {
        if (clients[i].url.startsWith(self.location.origin)) {
          return clients[i].focus();
        }
      }
      return self.clients.openWindow(path);
    })
  );
});

// purgePages drops the rendered-page cache. The shell is public and stays.
function purgePages() {
  return caches.delete(PAGES_CACHE);
}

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
  await putIfCacheable(request, response, SHELL_CACHE);
  return response;
}

// networkFirst prefers a fresh page (a webmail must not show stale mail while
// online) and falls back to the cached copy, then to the offline document.
async function networkFirst(request) {
  try {
    const response = await fetch(request);
    // A redirected navigation was bounced to the sign-in page: the session has
    // ended, so the previous session's cached pages must not survive.
    if (response.redirected) {
      await purgePages();
      return response;
    }
    if (isLoginResponse(response)) {
      await purgePages();
      return response;
    }
    await putIfCacheable(request, response, PAGES_CACHE);
    return response;
  } catch {
    const cached = await caches.match(request);
    if (cached) {
      if (!isPageExpired(cached)) {
        return cached;
      }
      // Too old to trust: drop it so it cannot be served to the next user of
      // this browser profile, then fall through to the offline document.
      const pages = await caches.open(PAGES_CACHE);
      await pages.delete(request);
    }
    const offline = await caches.match(OFFLINE_URL);
    if (offline) {
      return offline;
    }
    return plainResponse(503, "Offline");
  }
}

// putIfCacheable stores a response unless it is an error, a redirect (an expired
// session bouncing to /login), or explicitly uncacheable. The sign-in page is
// never stored, so a logged-out navigation cannot feed the page cache.
async function putIfCacheable(request, response, cacheName) {
  if (!response || !response.ok || response.redirected) {
    return;
  }
  if (isLoginResponse(response)) {
    return;
  }
  const control = response.headers.get("Cache-Control") || "";
  if (control.includes("no-store")) {
    return;
  }
  const cache = await caches.open(cacheName);
  // Only the page cache is stamped: the shell is public and never aged out.
  const stored =
    cacheName === PAGES_CACHE ? stampCachedAt(response.clone()) : response.clone();
  await cache.put(request, stored);
}

// stampCachedAt returns a copy of a page response carrying when it was stored,
// so the offline fallback can age it out.
function stampCachedAt(response) {
  const headers = new Headers(response.headers);
  headers.set(CACHED_AT_HEADER, String(Date.now()));
  return new Response(response.body, {
    status: response.status,
    statusText: response.statusText,
    headers: headers,
  });
}

// isPageExpired reports whether a cached page has outlived
// PAGE_CACHE_MAX_AGE_MS. A page stored with no stamp — one cached before this
// bound existed — cannot be aged, so it is treated as expired rather than served
// forever.
function isPageExpired(response) {
  const at = Number(response.headers.get(CACHED_AT_HEADER));
  if (!Number.isFinite(at) || at <= 0) {
    return true;
  }
  return Date.now() - at > PAGE_CACHE_MAX_AGE_MS;
}

function isLoginResponse(response) {
  try {
    return new URL(response.url).pathname === LOGIN_PATH;
  } catch {
    return false;
  }
}

function plainResponse(status, body) {
  return new Response(body, {
    status: status,
    headers: { "Content-Type": "text/plain; charset=utf-8" },
  });
}
