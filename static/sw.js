// Service worker for the squaresphere PWA.
//
// Strategy:
//   * precached shell/static assets -> cache-first
//   * same-origin navigations      -> network only, with the offline document as
//                                     the fallback when the network is gone
//   * everything else, every non-GET, and every htmx fragment -> network only
//
// What the cache may hold: **public static assets only**. A rendered page is an
// authenticated response — it carries message text and a CSRF token minted for
// one session — so no navigation response is ever stored, not even briefly.
// Storing one left the previous user's mail in Cache Storage after a server-side
// session end, and a token from a dead session is both useless and a leak.
//
// The one cache, then, is the shell: app.css, the scripts, the icons and
// offline.html, every entry public and precachable before sign-in. Offline mail
// reading is deliberately not offered; a navigation that cannot reach the
// network gets offline.html, which says so.
//
// htmx fragment requests are deliberately NOT intercepted. A fragment is an
// interactive response — a search, a calendar "Next", a validation error — and
// serving one from a cache would show the previous result for every click.
// Mutations are never cached or replayed.
//
// Caches left by earlier versions (squaresphere-pages-*) held rendered mail. They are
// deleted on activate, so an upgrading browser drops what the old contract
// stored, and again on every session-end signal.
"use strict";

// Bump a version to drop the matching previous cache on activate.
const SHELL_CACHE = "squaresphere-shell-v2";
const CACHE_PREFIX = "squaresphere-";
// PAGE_CACHE_PREFIX names the caches previous versions filled with rendered
// pages. Nothing fills one now; every worker deletes any it finds.
const PAGE_CACHE_PREFIX = "squaresphere-pages-";
// LEGACY_PREFIXES names the cache prefixes the app used before the rename to
// squaresphere (ADR-0034). A browser that last saw the old name still holds
// webmail-* caches the new prefixes can never match, so both purge paths claim
// them too. The list goes at v2.1, together with the env fallback.
const LEGACY_PREFIXES = ["webmail-"];
const OFFLINE_URL = "/static/offline.html";
const LOGIN_PATH = "/login";

// The shell: everything needed to render the offline document. Every entry is
// public, so precaching works before the user signs in.
const SHELL_ASSETS = [
  "/static/app.css",
  "/static/htmx.min.js",
  "/static/compose.js",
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
            if (name.startsWith(PAGE_CACHE_PREFIX)) {
              return caches.delete(name);
            }
            if (name.startsWith(CACHE_PREFIX) && name !== SHELL_CACHE) {
              return caches.delete(name);
            }
            if (LEGACY_PREFIXES.some(function (legacy) { return name.startsWith(legacy); })) {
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

// The page tells the worker the session has ended (logout, or the sign-in form
// being shown), which must drop anything a previous session could have left —
// including the rendered-page caches older versions filled — and its reminders.
self.addEventListener("message", function (event) {
  const data = event.data || {};
  switch (data.type) {
    case "session-ended":
      clearAlarms();
      event.waitUntil(purgeSessionCaches());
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
          tag: "squaresphere-alarm-" + key,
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

// Clicking a reminder focuses the app (or opens the calendar). Push
// reminders prefer the calendar surface; a notification carrying no path is
// either kind, so the focus order is: any app window, else open /calendar.
self.addEventListener("notificationclick", function (event) {
  event.notification.close();
  const path = (event.notification.data && event.notification.data.path) || "/calendar";
  event.waitUntil(
    self.clients.matchAll({ type: "window", includeUncontrolled: true }).then(function (clients) {
      // Prefer the notification's own surface, then any app window.
      for (let i = 0; i < clients.length; i++) {
        try {
          if (new URL(clients[i].url).pathname.startsWith(path)) {
            return clients[i].focus();
          }
        } catch (e) { /* a client URL that does not parse is skipped */ }
      }
      for (let i = 0; i < clients.length; i++) {
        if (clients[i].url.startsWith(self.location.origin)) {
          return clients[i].focus();
        }
      }
      return self.clients.openWindow(path);
    })
  );
});

// purgeSessionCaches deletes every cache holding — or that used to hold —
// authenticated content. The shell is public and stays, so offline still works.
function purgeSessionCaches() {
  return caches.keys().then(function (names) {
    return Promise.all(
      names.map(function (name) {
        if (name.startsWith(PAGE_CACHE_PREFIX)) {
          return caches.delete(name);
        }
        if (LEGACY_PREFIXES.some(function (legacy) { return name.startsWith(legacy); })) {
          return caches.delete(name);
        }
        return undefined;
      })
    );
  });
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
      event.respondWith(offlineFallbackFetch(request));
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
  if (isCacheableAsset(response)) {
    const cache = await caches.open(SHELL_CACHE);
    await cache.put(request, response.clone());
  }
  return response;
}

// offlineFallbackFetch prefers the live page and never stores it: a rendered
// page is authenticated content. A redirect to the sign-in page means the
// session ended, so any cache an older version left is dropped on the way.
async function offlineFallbackFetch(request) {
  try {
    const response = await fetch(request);
    if (response.redirected || isLoginResponse(response)) {
      await purgeSessionCaches();
    }
    return response;
  } catch {
    const offline = await caches.match(OFFLINE_URL);
    if (offline) {
      return offline;
    }
    return plainResponse(503, "Offline");
  }
}

// isCacheableAsset reports whether a fetched static asset may be stored: only a
// plain 200 is stored, never an error or a redirect.
function isCacheableAsset(response) {
  return Boolean(response) && response.ok && !response.redirected;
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

// Calendar reminders over Web Push (ticket 6): the server's reminder sweep
// delivers an aes128gcm-encrypted payload that the browser decrypts to the
// JSON below before this handler runs. The notification is shown only when
// the app's own alarms could not have fired in a visible page — the page's
// calendar-alarms.js scheduler remains the first line; a push that arrives
// while the page is open races it, and showing both would be a double
// notification. The simplest honest rule: skip display when a mail/calendar
// page is open (clients.matchAll with includeUncontrolled), because the
// in-page scheduler owns reminders there.
self.addEventListener("push", (event) => {
  let payload = {};
  try {
    payload = event.data ? event.data.json() : {};
  } catch {
    payload = { title: "Calendar reminder", body: "A reminder is due." };
  }
  const title = payload.title || "Calendar reminder";
  const options = {
    body: payload.body || "",
    data: { firesAt: payload.fires_at || "" },
    tag: "squaresphere-reminder", // one pending reminder replaces the previous
  };
  event.waitUntil(
    (async () => {
      const clients = await self.clients.matchAll({ type: "window", includeUncontrolled: true });
      // The local scheduler owns reminders where a calendar page posted its
      // alarm schedule (its timers are live here in the worker) — a push
      // there would double-notify. A /mail page owns nothing: dropping the
      // push there would lose the reminder entirely.
      const schedulerOwns = alarmTimers.size > 0 || clients.some(function (c) {
        try {
          return new URL(c.url).pathname.startsWith("/calendar");
        } catch {
          return false;
        }
      });
      if (schedulerOwns) return;
      await self.registration.showNotification(title, options);
    })()
  );
});

