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
//
// Two caches, because one of them is sensitive. The shell holds only public
// static assets and is shared safely; the page cache holds rendered mail and is
// purged whenever the session ends, so a second user on the same browser profile
// can never be served the first user's pages (see purgePages).
"use strict";

// Bump a version to drop the matching previous cache on activate.
const SHELL_CACHE = "webmail-shell-v1";
const PAGES_CACHE = "webmail-pages-v1";
const CACHE_PREFIX = "webmail-";
const OFFLINE_URL = "/static/offline.html";
const LOGIN_PATH = "/login";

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
      return cached;
    }
    const offline = await caches.match(OFFLINE_URL);
    if (offline) {
      return offline;
    }
    return plainResponse(503, "Offline");
  }
}

// staleWhileRevalidate answers an htmx fragment from the cache immediately and
// refreshes it in the background, so fragments feel instant and stay fresh.
function staleWhileRevalidate(event) {
  const request = event.request;
  const fresh = fetch(request)
    .then(function (response) {
      // A redirected or sign-in response means the session has ended (an htmx
      // fragment fetch bounced to the login page). Drop the previous session's
      // pages, or the next user's fragments would flash them from the cache.
      if (response.redirected || isLoginResponse(response)) {
        return purgePages().then(function () {
          return response;
        });
      }
      return putIfCacheable(request, response, PAGES_CACHE).then(function () {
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
        return response || plainResponse(503, "Offline");
      })
    );
  });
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
  await cache.put(request, response.clone());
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
