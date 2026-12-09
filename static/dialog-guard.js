// The page's open-dialog counter.
//
// A modal is not one component's business. While one is open the page-level keys
// must stop dispatching, and the realtime long poll must not swap fresh rows
// underneath the modal's target. Both consumers ask this file, so "a dialog is
// open" has one spelling and no component has to add its own
// `if (dialog && dialog.open) return` — the per-component stopPropagation chain
// DESIGN.md rules out.
//
// The state is a counter plus the set of open elements, never a DOM query per
// keystroke: a modal can only open or close through a handful of events, so
// reading the document on every key press to learn one boolean buys nothing.
//
// Elements opt in with a `data-dialog-guard` attribute, which bindAll reads on
// DOMContentLoaded and after every htmx swap, so a dialog the server renders
// registers without template-specific script. A native <dialog> is the surface
// this automates: the browser's own `toggle` event reports it opening and
// closing for every way in (showModal, show, the open attribute) and every way
// out (close(), Esc, a method="dialog" form), so nothing here patches the
// element's methods.
(function () {
  "use strict";

  var MARKER = "[data-dialog-guard]";
  var COUNT_EVENT = "squaresphere:dialog-count";

  // openDialogs holds the guarded elements that are currently open, and doubles
  // as the counter: removing an element twice can only succeed once, so a dialog
  // that both closes through close() and fires its own toggle event cannot drive
  // the count below zero.
  var openDialogs = new Set();

  // bound holds the elements already wired, so a swap that re-runs bindAll over
  // the whole document does not stack duplicate listeners on the ones it keeps.
  var bound = new WeakSet();

  function count() {
    return openDialogs.size;
  }

  function active() {
    return openDialogs.size > 0;
  }

  // announce reports a count that crossed zero, in either direction: the
  // realtime poller pauses on the way up and re-arms on the way down. A change
  // between two non-zero counts is deliberately silent — nothing outside cares
  // which modal is open, only that one is.
  function announce() {
    document.body.dispatchEvent(
      new CustomEvent(COUNT_EVENT, { detail: { count: openDialogs.size }, bubbles: true })
    );
  }

  // open records el as open. It is idempotent, and it is what a caller reaches
  // for when it opens a modal that is not a native <dialog>.
  function open(el) {
    if (!el || openDialogs.has(el)) return;
    openDialogs.add(el);
    if (openDialogs.size === 1) announce();
  }

  // close drops el from the count. It only tracks the counter: dismissing the
  // element itself stays the caller's own business.
  function close(el) {
    if (!el || !openDialogs.delete(el)) return;
    if (openDialogs.size === 0) announce();
  }

  // bind wires one guarded element to the browser's own open/close report.
  function bind(el) {
    if (bound.has(el)) return;
    bound.add(el);
    el.addEventListener("toggle", function (event) {
      if (event.newState === "open") open(el);
      else close(el);
    });
  }

  // sync re-derives the count from the document. It runs at load and after every
  // swap, where a guarded element can arrive already open or leave the document
  // without ever closing, and it is the only place the DOM is read. open and
  // close are idempotent, so a pass that changes nothing announces nothing.
  function sync() {
    openDialogs.forEach(function (el) {
      if (!el.isConnected || !el.open) close(el);
    });
    var marked = document.querySelectorAll(MARKER);
    for (var i = 0; i < marked.length; i++) {
      bind(marked[i]);
      if (marked[i].open) open(marked[i]);
    }
  }

  // A deferred script runs before DOMContentLoaded, so this listener is in place
  // for the first page; the same handler is what every htmx swap calls.
  document.addEventListener("DOMContentLoaded", sync);
  document.addEventListener("htmx:after:swap", sync);

  window.squaresphere = window.squaresphere || {};
  window.squaresphere.dialogs = {
    open: open,
    close: close,
    active: active,
    count: count,
  };
})();
