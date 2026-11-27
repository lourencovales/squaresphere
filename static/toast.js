// Dismissal of the undo toast.
//
// A reversible mail action answers with a toast (#toast in base.html) that
// offers the undo as a form post. That offer is not a permanent record: the
// server keeps the action undoable for internal/undo's DefaultTimeout, so a toast
// that outlived that window would advertise an undo that cannot run. This script
// removes it after the same 30 seconds.
//
// Removing the node is the whole dismissal. The sheet declares no transition and
// no keyframes (DESIGN.md's motion rule), so the toast goes whole rather than
// fading, and there is nothing to wait for.
//
// It lives here rather than in static/ui.js because that file is the page's
// announcement and focus layer, and it makes no timer of its own: #toast is a
// live region, so the sentence an action swaps into it is announced because the
// region was already there — nothing here speaks.
(function () {
  "use strict";

  // TOAST_TIMEOUT is internal/undo.DefaultTimeout in milliseconds. The two are
  // asserted equal by internal/server's toast test, so neither can drift.
  var TOAST_TIMEOUT = 30000;
  var timer = 0;

  function dismissLater() {
    var region = document.getElementById("toast");
    var toast = region && region.querySelector(".toast");
    if (!toast) return;
    window.clearTimeout(timer);
    timer = window.setTimeout(function () {
      toast.remove();
    }, TOAST_TIMEOUT);
  }

  // Every settlement, because the toast can arrive as the swap's main content or
  // as an out-of-band one, and re-arming restarts the window for the toast
  // actually on screen.
  document.addEventListener("htmx:after:settle", dismissLater);
})();
