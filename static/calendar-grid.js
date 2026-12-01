// Calendar hour grid: drag-to-move, drag-to-resize, and keyboard move/resize
// (ticket 05, v0.8).
//
// The day and week views render each timed event as a positioned .grid-event
// carrying its absolute start/end, its day column's local-midnight window, and
// the edit form's fields as data attributes. This script is a progressive
// enhancement over the edit form: a pointer drag or an arrow key change the
// block's time and post it back through the same /calendar/save form the edit
// dialog uses, so the persisted change reuses the SEQUENCE and invitation
// rules. Without it the title link still opens the edit form.
//
// The script is CSP-clean (external file, no inline script) and idempotent: it
// installs delegated listeners on the document once, so re-execution after an
// htmx swap of #calendar is a no-op.
(function () {
  "use strict";

  if (window.__calendarGridInstalled) return;
  window.__calendarGridInstalled = true;

  var SNAP_MS = 15 * 60 * 1000;
  var MOVE_THRESHOLD = 3;
  var drag = null;

  // pendingFocus is the block a keyboard move/resize just submitted; the swap
  // that replaces #calendar destroys the focused element, so the next
  // htmx:after:swap re-focuses the re-rendered block that carries the same
  // identity. It is null after a pointer drag, which must not steal focus.
  var pendingFocus = null;

  function saveForm() {
    return document.querySelector("#calendar .calendar-grid-save");
  }

  function setField(form, name, value, enabled) {
    var el = form.elements[name];
    if (!el) return;
    el.disabled = !enabled;
    el.value = enabled ? value : "";
  }

  // wall renders an instant as the local wall-clock value (YYYY-MM-DDTHH:MM)
  // the save path parses in the event's timezone. It falls back to the
  // browser's own zone when the stored TZID is not one Intl recognises; persist
  // pairs it with effectiveZone so the posted timezone field matches the wall
  // time it produces.
  function wall(ms, timeZone) {
    var base = { year: "numeric", month: "2-digit", day: "2-digit", hour: "2-digit", minute: "2-digit", hour12: false };
    var fmt;
    try {
      fmt = new Intl.DateTimeFormat("en-US", Object.assign({ timeZone: timeZone }, base));
    } catch {
      fmt = new Intl.DateTimeFormat("en-US", base);
    }
    var parts = fmt.formatToParts(new Date(ms));
    var o = {};
    for (var i = 0; i < parts.length; i++) {
      o[parts[i].type] = parts[i].value;
    }
    var hour = o.hour === "24" ? "00" : o.hour;
    return o.year + "-" + o.month + "-" + o.day + "T" + hour + ":" + o.minute;
  }

  // effectiveZone returns the timezone the drag should post: the stored TZID
  // when Intl accepts it, otherwise the browser's own resolved zone. wall()
  // falls back to that zone for the wall time, so the posted timezone field
  // must fall back with it or the server would parse a browser-zone wall time
  // in an unresolvable zone.
  function effectiveZone(timeZone) {
    if (timeZone) {
      try {
        new Intl.DateTimeFormat("en-US", { timeZone: timeZone });
        return timeZone;
      } catch {
        // Fall through to the browser zone.
      }
    }
    return Intl.DateTimeFormat().resolvedOptions().timeZone;
  }

  function snap(ms) {
    return Math.round(ms / SNAP_MS) * SNAP_MS;
  }

  // windowOf reads a block's day column: the pixel height and the absolute
  // local-midnight window the drag maps between pixels and time.
  function windowOf(block) {
    var column = block.closest(".hourgrid-day");
    var rect = column.getBoundingClientRect();
    return {
      start: Date.parse(column.getAttribute("data-day-start")),
      end: Date.parse(column.getAttribute("data-day-end")),
      height: rect.height,
    };
  }

  function blockWindow(block) {
    return {
      start: Date.parse(block.getAttribute("data-start")),
      end: Date.parse(block.getAttribute("data-end")),
    };
  }

  // paint shows a candidate window live, as percentages of the column.
  function paint(block, win, start, end) {
    var span = win.end - win.start;
    block.style.setProperty("--top", ((start - win.start) / span) * 100 + "%");
    block.style.setProperty("--height", ((end - start) / span) * 100 + "%");
  }

  // clampMove keeps a moved window inside its day, preserving its duration.
  function clampMove(win, start, end) {
    var duration = end - start;
    if (start < win.start) {
      start = win.start;
      end = start + duration;
    }
    if (end > win.end) {
      end = win.end;
      start = end - duration;
    }
    if (start < win.start) start = win.start;
    return { start: start, end: end };
  }

  // persist fills the hidden save form from the block and submits it through
  // htmx, which swaps the re-rendered view back into #calendar. restoreFocus
  // records the block's identity so the after-swap handler can return keyboard
  // focus to the re-rendered block.
  function persist(block, start, end, restoreFocus) {
    var form = saveForm();
    if (!form) return;
    var tz = effectiveZone(block.getAttribute("data-timezone"));
    setField(form, "path", block.getAttribute("data-path"), true);
    setField(form, "uid", block.getAttribute("data-uid"), true);
    setField(form, "calendar", block.getAttribute("data-calendar"), true);
    setField(form, "title", block.getAttribute("data-title"), true);
    setField(form, "timezone", tz, true);
    setField(form, "from", wall(start, tz), true);
    setField(form, "to", wall(end, tz), true);

    // A recurring occurrence is edited as a single instance (scope occurrence);
    // the stored attendee list and organizer ride along so a time change still
    // follows the invitation rules. A personal event sends neither. The scope
    // the block carries is read back rather than assumed, so the metadata the
    // template emits and the field the save path receives stay one contract.
    var recurring = block.getAttribute("data-recurring") === "1";
    var recurrenceID = block.getAttribute("data-recurrence-id") || "";
    var scope = block.getAttribute("data-scope") || "occurrence";
    setField(form, "recurring", "1", recurring);
    setField(form, "recurrence_id", recurrenceID, recurring && recurrenceID !== "");
    setField(form, "scope", scope, recurring && scope !== "");
    var attendees = block.getAttribute("data-attendees") || "";
    setField(form, "attendees", attendees, attendees !== "");
    var organizer = block.getAttribute("data-organizer") || "";
    setField(form, "organizer", organizer, organizer !== "");

    if (restoreFocus) {
      pendingFocus = {
        uid: block.getAttribute("data-uid") || "",
        recurrenceID: recurrenceID,
      };
    }
    form.requestSubmit();
  }

  // onAfterSwap returns keyboard focus to the re-rendered block after a
  // keyboard move/resize swapped #calendar. It matches on uid and
  // recurrence-id so a recurring occurrence re-focuses its own override and a
  // non-recurring event matches on the empty recurrence id.
  function onAfterSwap() {
    var target = pendingFocus;
    pendingFocus = null;
    if (!target) return;
    var blocks = document.querySelectorAll("#calendar .grid-event");
    for (var i = 0; i < blocks.length; i++) {
      if ((blocks[i].getAttribute("data-uid") || "") === target.uid &&
        (blocks[i].getAttribute("data-recurrence-id") || "") === target.recurrenceID) {
        blocks[i].focus();
        return;
      }
    }
  }

  // onPointerDown only arms a candidate drag; it claims nothing. The capture,
  // the prevented default and the dragging style belong to beginDrag, which
  // runs once the press has actually become a drag. Taking the capture here
  // retargets the following pointerup to the block, so the click is dispatched
  // at the block div and never at the title anchor inside it — and a plain
  // click, which is how the day and week grids open an event, would be lost.
  function onPointerDown(event) {
    if (event.button !== 0) return;
    var block = event.target.closest(".grid-event");
    if (!block) return;
    var win = windowOf(block);
    var original = blockWindow(block);
    drag = {
      block: block,
      resize: !!event.target.closest("[data-grid-resize]"),
      pointerId: event.pointerId,
      x: event.clientX,
      y: event.clientY,
      win: win,
      original: original,
      start: original.start,
      end: original.end,
      moved: false,
      claimed: false,
    };
  }

  // beginDrag claims a press that has crossed the move threshold: the capture
  // keeps tracking when the pointer outruns the block, preventDefault stops the
  // press from becoming a text selection, and the block takes the dragging
  // style. Until then the press is an ordinary click the browser still
  // delivers to whatever the pointer is on.
  function beginDrag(event) {
    if (drag.claimed) return;
    drag.claimed = true;
    drag.block.classList.add("dragging");
    try {
      drag.block.setPointerCapture(drag.pointerId);
    } catch {
      // Pointer capture is best-effort; the document listeners still track.
    }
    event.preventDefault();
  }

  function onPointerMove(event) {
    if (!drag || event.pointerId !== drag.pointerId) return;
    if (Math.abs(event.clientY - drag.y) > MOVE_THRESHOLD || Math.abs(event.clientX - drag.x) > MOVE_THRESHOLD) {
      drag.moved = true;
      beginDrag(event);
    }
    var delta = ((event.clientY - drag.y) / drag.win.height) * (drag.win.end - drag.win.start);
    if (drag.resize) {
      drag.start = drag.original.start;
      drag.end = Math.max(drag.start + SNAP_MS, drag.original.end + delta);
      if (drag.end > drag.win.end) drag.end = drag.win.end;
    } else {
      var moved = clampMove(drag.win, drag.original.start + delta, drag.original.end + delta);
      drag.start = moved.start;
      drag.end = moved.end;
    }
    paint(drag.block, drag.win, drag.start, drag.end);
  }

  // onPointerCancel drops an interrupted gesture: the pointer was taken away
  // (a browser gesture, the window losing focus), so there is no release to
  // persist and no click follows. It must not leave the suppress flag a
  // completed drag sets, because that flag would swallow the next genuine
  // click on the block.
  function onPointerCancel(event) {
    if (!drag || event.pointerId !== drag.pointerId) return;
    var d = drag;
    drag = null;
    d.block.classList.remove("dragging");
    delete d.block.dataset.suppressClick;
    try {
      d.block.releasePointerCapture(event.pointerId);
    } catch {
      // Already released.
    }
  }

  function onPointerUp(event) {
    if (!drag || event.pointerId !== drag.pointerId) return;
    var d = drag;
    drag = null;
    d.block.classList.remove("dragging");
    try {
      d.block.releasePointerCapture(event.pointerId);
    } catch {
      // Already released.
    }
    if (!d.moved) return;
    // A drag ends in a click on the block; swallow it so it does not open the
    // edit form.
    d.block.dataset.suppressClick = "1";
    var start = snap(d.start);
    var end = Math.max(start + SNAP_MS, snap(d.end));
    if (end > d.win.end) {
      end = d.win.end;
      start = Math.min(start, end - SNAP_MS);
    }
    persist(d.block, start, end, false);
  }

  function onClick(event) {
    var block = event.target.closest(".grid-event");
    if (block && block.dataset.suppressClick === "1") {
      delete block.dataset.suppressClick;
      event.preventDefault();
      event.stopPropagation();
    }
  }

  function onKeyDown(event) {
    var block = event.target.closest(".grid-event");
    if (!block) return;
    if (event.key === "Enter" || event.key === " ") {
      var link = block.querySelector("a.title");
      if (link) {
        event.preventDefault();
        link.click();
      }
      return;
    }
    if (event.key !== "ArrowUp" && event.key !== "ArrowDown") return;
    event.preventDefault();
    var win = windowOf(block);
    var original = blockWindow(block);
    var start, end;
    if (event.shiftKey) {
      // Resize: move the end, keeping at least one snap increment.
      start = original.start;
      end = event.key === "ArrowUp" ? original.end - SNAP_MS : original.end + SNAP_MS;
      end = Math.max(start + SNAP_MS, Math.min(win.end, end));
    } else {
      var duration = original.end - original.start;
      var moved = clampMove(win, event.key === "ArrowUp" ? original.start - SNAP_MS : original.start + SNAP_MS,
        event.key === "ArrowUp" ? original.end - SNAP_MS : original.end + SNAP_MS);
      start = moved.start;
      end = moved.start + duration;
    }
    paint(block, win, start, end);
    persist(block, start, end, true);
  }

  document.addEventListener("pointerdown", onPointerDown, true);
  document.addEventListener("pointermove", onPointerMove, true);
  document.addEventListener("pointerup", onPointerUp, true);
  document.addEventListener("pointercancel", onPointerCancel, true);
  document.addEventListener("click", onClick, true);
  document.addEventListener("keydown", onKeyDown);
  document.addEventListener("htmx:after:swap", onAfterSwap);
})();
