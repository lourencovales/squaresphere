// Live-region announcements, post-swap focus, and the field/error pairing.
//
// #announce-polite and #announce-assertive live in base.html, outside every
// htmx target, so they exist before any content changes: a screen reader only
// announces text inserted into a region that was already there. Every htmx
// settlement mirrors the role="status"/.saved and role="alert" text of the
// nodes it just inserted into the matching region, and the regions are emptied
// when the next request starts so a repeated message announces again.
//
// A fragment that replaces the control which opened it records
// data-focus-after-swap on its root; focus then moves to its [data-focus-target]
// (a region with no heading of its own, such as the message list), else its
// first heading, else #main, because the control the user was on no longer
// exists. The marker is opt-in per surface: a folder switch only re-renders the
// list under the link, so htmx restores focus to that link and nothing here
// fires.
//
// An error node that cannot share a fragment with the field it describes
// (compose status, search results) names that field with
// data-error-for="<field id>". The pairing is moved onto the field here, and
// dropped again once its error node has been swapped away.
//
// The swap target is marked busy for the length of its request: htmx names the
// element it is about to replace as detail.target, so that region carries
// aria-busy="true" from before:request until its fragment settles. A busy live
// region defers its own announcements, which keeps a screen reader from hearing
// an empty pane mid-swap. The marker is released on every way a request can end
// — settle, response error, send error — so a failed swap cannot leave a region
// marked busy, and therefore silent, forever.
//
// The undo toast (ticket 05) is not an announcement this file produces either:
// #toast is a live region in base.html, so the sentence an action swaps into it
// is read out because the region was already there. It is skipped when a
// settlement mirrors status text into the announcer, or the same sentence would
// be heard twice.
//
// Its dismissal is the one thing about it this file does not own: static/toast.js
// removes it after the window the server keeps the action undoable, because this
// file makes no timer (the footer's connectivity line must never poll).
//
// The footer's connectivity line is not an announcement this file produces: it
// mirrors navigator.onLine and changes only on a real online/offline transition.
(function () {
  "use strict";

  var POLITE = "announce-polite";
  var ASSERTIVE = "announce-assertive";
  var MARKER = "[data-focus-after-swap]";
  var TOAST = "toast";

  function region(id) {
    return document.getElementById(id);
  }

  // collect returns the elements of nodes that match selector, including the
  // nodes themselves: a settled fragment's top-level node may be the status.
  function collect(nodes, selector) {
    var found = [];
    for (var i = 0; i < nodes.length; i++) {
      var node = nodes[i];
      if (!node || node.nodeType !== 1) continue;
      if (node.matches(selector)) found.push(node);
      found.push.apply(found, node.querySelectorAll(selector));
    }
    return found;
  }

  // message returns the first announcing node's text that is neither hidden nor
  // one of the announcer's own children.
  function message(nodes, selector) {
    var found = collect(nodes, selector);
    for (var i = 0; i < found.length; i++) {
      var node = found[i];
      if (node.closest("#" + POLITE + ", #" + ASSERTIVE + ", #" + TOAST)) continue;
      if (node.closest(".htmx-indicator, [aria-hidden=\"true\"]")) continue;
      var text = (node.textContent || "").replace(/\s+/g, " ").trim();
      if (text) return text;
    }
    return "";
  }

  function announce(id, text) {
    var target = region(id);
    if (target && text) target.textContent = text;
  }

  function clearAnnouncements() {
    var polite = region(POLITE);
    var assertive = region(ASSERTIVE);
    if (polite) polite.textContent = "";
    if (assertive) assertive.textContent = "";
  }

  // focusTarget picks where focus lands inside a marked region: an explicit
  // [data-focus-target] first (the marker itself or a descendant), then the
  // first heading, then #main as the floor.
  function focusTarget(marker) {
    var target = marker.querySelector("[data-focus-target]");
    if (!target && marker.matches("[data-focus-target]")) target = marker;
    if (!target) target = marker.querySelector("h1, h2, h3");
    return target || region("main");
  }

  // focusMarked moves focus into a region that replaced the control which
  // opened it. A region that already contains the focus is left alone.
  function focusMarked(nodes) {
    var marked = collect(nodes, MARKER);
    for (var i = 0; i < marked.length; i++) {
      if (marked[i].contains(document.activeElement)) continue;
      var target = focusTarget(marked[i]);
      if (!target) continue;
      if (!target.hasAttribute("tabindex")) target.setAttribute("tabindex", "-1");
      target.focus();
      return;
    }
  }

  // fieldErrors pairs a field with the error node currently describing it.
  var fieldErrors = [];

  // clearResolved drops the pairing of an error node that a swap has removed,
  // so a corrected field does not keep a stale aria-invalid.
  function clearResolved() {
    fieldErrors = fieldErrors.filter(function (pair) {
      if (pair.error.isConnected) return true;
      pair.field.removeAttribute("aria-invalid");
      pair.field.removeAttribute("aria-describedby");
      return false;
    });
  }

  function applyFieldErrors(nodes) {
    var errors = collect(nodes, "[data-error-for]");
    for (var i = 0; i < errors.length; i++) {
      var field = document.getElementById(errors[i].getAttribute("data-error-for"));
      if (!field || !errors[i].id) continue;
      fieldErrors = fieldErrors.filter(function (pair) { return pair.field !== field; });
      field.setAttribute("aria-invalid", "true");
      field.setAttribute("aria-describedby", errors[i].id);
      fieldErrors.push({ field: field, error: errors[i] });
    }
  }

  // showConnectivity mirrors the browser's own connectivity into the footer's
  // #connectivity line. The document renders "Online"; the text is rewritten
  // only when it differs, so a reader whose browser is online hears nothing on
  // load and role="status" announces one change per transition. The browser
  // owns detection: no polling, no request, no endpoint.
  var ONLINE = "Online";
  var OFFLINE = "Offline";

  function showConnectivity() {
    var status = region("connectivity");
    if (!status) return;
    var text = navigator.onLine ? ONLINE : OFFLINE;
    if ((status.textContent || "").trim() === text) return;
    status.textContent = text;
  }

  window.addEventListener("online", showConnectivity);
  window.addEventListener("offline", showConnectivity);
  showConnectivity();

  // The message view's More disclosure (`.message-actions-more` in app.css) is
  // a native <details> whose open panel is taken out of flow, so opening it
  // overlays the message body instead of pushing it down. Out of flow is what
  // makes these two additions load-bearing rather than decoration: a bare
  // <details> has no light dismiss, and content the panel covers can still take
  // focus, which is a WCAG 2.4.11 (focus not obscured) failure — the operator's
  // report was the layout shift, and the overlay alone would trade it for a
  // worse one.
  //
  //   - Escape closes the open panel and returns focus to its summary, the way
  //     the app bar's menu does (static/session-menu.js). The key is swallowed
  //     once an open panel has handled it for the same reason there: the page's
  //     own Escape closes the message, and an open panel is the topmost thing on
  //     screen.
  //   - Focus leaving the disclosure closes it, so tabbing past the last revealed
  //     action never leaves an overlay over the content focus moves to. Focus
  //     moving between the revealed actions stays inside the details, so only a
  //     focusout whose new target is outside closes.
  //
  // The summary keeps its own click, Enter and Space behaviour and its own
  // expanded state: nothing here opens or toggles the panel, so the two cannot
  // fight over `open`. With JavaScript off the panel stays open until it is
  // toggled again — today's in-flow disclosure, which is the acceptable fallback.
  var MORE = ".message-actions-more";

  // closeMore shuts a panel, and returns focus to its control when refocus is
  // asked for, so a keyboard user lands on the button that opened it.
  function closeMore(details, refocus) {
    details.open = false;
    if (!refocus) return;
    var summary = details.querySelector("summary");
    if (summary) summary.focus();
  }

  // Escape is read in the capture phase: while the panel is open it is the
  // topmost thing on screen, so it claims the key before the page's own ladder
  // (static/keyboard.js, on the same target) closes the message behind it.
  document.addEventListener(
    "keydown",
    function (event) {
      if (event.key !== "Escape") return;
      var panels = document.querySelectorAll(MORE + "[open]");
      if (!panels.length) return;
      event.preventDefault();
      event.stopPropagation();
      closeMore(panels[panels.length - 1], true);
    },
    true,
  );

  // focusout bubbles, so one listener covers a panel swapped in at any time. A
  // relatedTarget of null means focus left the document's focusables entirely,
  // which is also outside the disclosure.
  document.addEventListener("focusout", function (event) {
    var target = event.target;
    var details = target && target.closest ? target.closest(MORE) : null;
    if (!details || !details.open) return;
    var next = event.relatedTarget;
    if (next && details.contains(next)) return;
    closeMore(details, false);
  });

  // busyTargets is the set of swap targets whose request is still in flight. An
  // array rather than a Set because a target can only be busy once, and the
  // bookkeeping is two operations.
  var busyTargets = [];

  // markBusy marks the element htmx is about to swap as busy, once per request.
  function markBusy(target) {
    if (!target || target.nodeType !== 1 || busyTargets.indexOf(target) !== -1) return;
    target.setAttribute("aria-busy", "true");
    busyTargets.push(target);
  }

  // clearBusy releases the marker on an element that has finished (or failed)
  // its request. A target that was never marked is left alone.
  function clearBusy(target) {
    var i = target ? busyTargets.indexOf(target) : -1;
    if (i === -1) return;
    busyTargets[i].removeAttribute("aria-busy");
    busyTargets.splice(i, 1);
  }

  document.addEventListener("htmx:before:request", function (event) {
    clearAnnouncements();
    markBusy(event.detail && event.detail.target);
  });

  // A request that never settles still has to release the marker: the target
  // keeps the content it had, which is not busy.
  document.addEventListener("htmx:responseError", function (event) {
    clearBusy(event.detail && event.detail.target);
  });
  document.addEventListener("htmx:sendError", function (event) {
    clearBusy(event.detail && event.detail.target);
  });

  // The settlement event, not htmx:after:swap, is the one that names the nodes
  // the swap inserted (detail.newContent); after:swap carries only the request
  // context, so it cannot tell a fresh fragment from a region that was already
  // on the page.
  document.addEventListener("htmx:after:settle", function (event) {
    clearBusy(event.detail && event.detail.target);
    var nodes = (event.detail && event.detail.newContent) || [];
    if (!nodes.length) return;
    announce(ASSERTIVE, message(nodes, "[role=\"alert\"]"));
    announce(POLITE, message(nodes, "[role=\"status\"], .saved"));
    clearResolved();
    applyFieldErrors(nodes);
    focusMarked(nodes);
  });
})();
