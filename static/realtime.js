// The realtime long poll must not swap while a modal is open.
//
// templates/partials/realtime.html arms a long poll that answers one mailbox
// change with the poller's own re-arm plus an out-of-band swap of the folder tree
// and the message list, which is nowhere near the poller itself. A modal such as
// the help dialog stays open across that answer, so applying it would replace the
// rows underneath the dialog and leave the dialog acting on a target that is no
// longer there.
//
// static/dialog-guard.js reports the open-dialog count, and this file holds the
// answer until the count returns to zero. htmx applies an answer by swapping the
// poller element and there is no way to defer a response once it has arrived, so
// the swap is cancelled and the same request is issued again on the way back
// down: the poll pauses, and no swap is ever applied under a modal.
(function () {
  "use strict";

  // POLLER_ID is the realtime poller element's id, rendered by
  // templates/partials/realtime.html.
  var POLLER_ID = "realtime";
  var COUNT_EVENT = "webmail:dialog-count";
  var BEFORE_SWAP = "htmx:before:swap";

  // paused records that an answer was cancelled and the poll still owes a
  // request, so closing a modal that happened to arrive with nothing in flight
  // does not arm a second long poll beside the live one.
  var paused = false;

  function poller() {
    return document.getElementById(POLLER_ID);
  }

  function dialogsActive() {
    var guard = window.webmail && window.webmail.dialogs;
    return guard ? guard.active() : false;
  }

  // A swap is this file's concern only when it is the poller's own answer, and
  // only while a modal owns the surface. Cancelling it cancels the whole answer,
  // out-of-band tasks included, because htmx skips every task when this event is
  // default-prevented.
  document.addEventListener(BEFORE_SWAP, function (event) {
    var context = event.detail && event.detail.ctx;
    var source = context && context.sourceElement;
    if (!source || source.id !== POLLER_ID) return;
    if (!dialogsActive()) return;
    event.preventDefault();
    paused = true;
  });

  // rearm asks for the answer the cancelled swap stood for. The poller element
  // survived that answer and its `load` trigger has already fired once, so the
  // request goes out through htmx's own entry point, against the poller's own
  // markup and into its own element.
  function rearm() {
    var el = poller();
    if (!paused || !el || dialogsActive()) return;
    if (!window.htmx) return;
    var url = el.getAttribute("hx-get");
    if (!url) return;
    paused = false;
    window.htmx.ajax("GET", url, { source: el, target: el, swap: "outerHTML" });
  }

  document.addEventListener(COUNT_EVENT, function (event) {
    var detail = event.detail || {};
    if (detail.count === 0) rearm();
  });
})();
