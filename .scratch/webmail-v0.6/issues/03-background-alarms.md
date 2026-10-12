# 03: Background calendar alarms

**Type:** task
**Blocked by:** 01
**Status:** resolved

Deliver `VALARM` notifications even when no tab is open, closing the v0.5
limitation. Best-effort at the service-worker level (see the spec non-goals).

## Work

- The page (on the calendar view) computes the pending alarms it already has and
  posts them to the worker (`postMessage`), which schedules each with a timer
  and shows a `Notification` when it fires.
- The worker re-requests the pending set on activation and on `periodicsync`
  (registered when the API exists, at the smallest allowed interval).
- `notificationclick` focuses an existing app window (or opens `/calendar`).
- Permission is requested from the existing consent control; a `denied` state
  stays inert and is surfaced as such.
- The timer approach and its limits (the browser may suspend the worker) are
  documented next to the worker and in the release notes.

## Acceptance criteria

- With the tab closed but the worker alive, a due alarm shows a notification.
- Clicking the notification focuses `/calendar`.
- No notification is shown when permission is not granted.
- The pending set is re-requested on activation, so a stale schedule is not
  kept after an event edit.
- The browser smoke harness asserts the worker receives the posted schedule and
  that the click handler is registered (the shell pins `Notification.permission`
  to `denied`, so the notification itself is asserted through the worker's
  handler, not the OS).

## Verification

- Worker logic (schedule diffing, click target) is a pure module; the rest is
  covered by the browser harness and the existing alarm unit tests.
- `gofmt`/`build`/`vet`/`test`; an independent `reviewer` pass.
