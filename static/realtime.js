// The realtime stream must not refresh page regions while a modal is open or a
// compose form owns the message pane.
//
// templates/partials/realtime.html holds one hx-sse:connect element per mail
// page; the /mail/events stream announces every watched mailbox's change as a
// squaresphere:change DOM event naming the mailbox that changed. This file decides
// what each event does:
//
//   - Normally both regions refresh: the message list re-fetches the view its
//     own data-refresh-url names (folder, page and quick filter as the user
//     left them), and the folder tree re-fetches for the unread badges.
//   - Under an open modal the refresh is dropped, not deferred into a queued
//     request: a swap applied under the help dialog would replace the rows
//     underneath it and leave the dialog acting on targets that are no longer
//     there. static/dialog-guard.js reports the open-dialog count; when it
//     returns to zero one refresh is issued, so nothing the stream announced
//     while the modal was open is lost.
//   - While a compose form owns the message pane the list refresh is dropped
//     without a catch-up: the draft must not be clobbered mid-edit, and the
//     next change event refreshes normally once the form is gone. This is the
//     same semantics the old long poll's compose suppression had.
//
// Reconnects are the extension's job: hx-sse reconnects with backoff and
// announces the last event it received through Last-Event-ID, which the
// endpoint answers with a folder re-sync — so a drop or a laptop resume does
// not wait out the next IDLE event.
(function () {
  "use strict";

  // STREAM_ID is the realtime connection element's id, rendered by
  // templates/partials/realtime.html. CHANGE_EVENT is the event name the
  // /mail/events stream sends for every watched mailbox's change.
  var STREAM_ID = "realtime";
  var CHANGE_EVENT = "squaresphere:change";
  var COUNT_EVENT = "squaresphere:dialog-count";

  // pending counts the change events dropped while a modal owned the surface,
  // so closing the modal issues one refresh that covers all of them.
  var pending = 0;

  function dialogsActive() {
    var guard = window.squaresphere && window.squaresphere.dialogs;
    return guard ? guard.active() : false;
  }

  function composing() {
    return !!document.getElementById("compose");
  }

  function streamAlive() {
    return !!document.getElementById(STREAM_ID);
  }

  // refreshList re-renders the message list from the view state its element
  // carries. The list is where the user's attention is, so it goes first.
  function refreshList() {
    var list = document.getElementById("message-list");
    if (!list || !list.dataset.refreshUrl || !window.htmx) return;
    window.htmx.ajax("GET", list.dataset.refreshUrl, {
      target: "#message-list",
      swap: "outerHTML",
      select: "#message-list"
    });
  }

  // refreshFolders re-renders the folder tree so its unread badges catch up.
  // The tree shows every folder's count, so any change event refreshes it.
  function refreshFolders() {
    var list = document.getElementById("message-list");
    if (!list || !list.dataset.folder || !window.htmx) return;
    window.htmx.ajax("GET", "/mail?folder=" + encodeURIComponent(list.dataset.folder), {
      target: "#folder-list",
      swap: "outerHTML",
      select: "#folder-list"
    });
  }

  // A change does its two refreshes only when nothing owns the surface. Under
  // a modal the event is dropped and counted for the catch-up; during a
  // compose it is dropped plain, matching the old poll's suppression.
  document.addEventListener(CHANGE_EVENT, function () {
    if (!streamAlive()) return; // a stale event from a removed page
    if (dialogsActive()) {
      pending++;
      return;
    }
    if (composing()) return;
    refreshList();
    refreshFolders();
  });

  // Closing the last modal issues the refresh the dropped events stood for:
  // one covers all of them, since both regions re-render whole.
  document.addEventListener(COUNT_EVENT, function (event) {
    if (!streamAlive()) return;
    var count = event.detail && typeof event.detail.count === "number" ? event.detail.count : 0;
    if (count > 0 || pending === 0) return;
    pending = 0;
    if (composing()) return;
    refreshList();
    refreshFolders();
  });
})();
