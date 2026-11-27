// Keyboard navigation for the mailbox.
//
// Every shortcut activates an existing htmx-enabled control rather than issuing
// its own request, so the server-rendered markup stays the single source of
// truth for what a key does:
//
//   j / k      make the next / previous message row current: the row takes the
//              visual selection and its .message-link takes DOM focus
//   o / Enter  open the current message (o clicks its .message-link; Enter on a
//              focused link is the browser's own activation)
//   r          reply   (clicks [data-shortcut-action="reply"])
//   d          delete  (clicks [data-shortcut-action="delete"])
//   f          forward (clicks [data-shortcut-action="forward"])
//   s          flag    (clicks [data-shortcut-action="flag"])
//   l          move to Reply Later: the opened message's own control when one is
//              on screen, otherwise the list's selection
//   a          move to Set Aside, by the same rule
//   x          toggle the focused row's selection (dispatches
//              webmail:selection-toggle for static/selection.js)
//   ;          focus the list's action bar ([data-bulk-actions])
//   /          focus the folder's quick filter (#quick-filter-q)
//   Ctrl+K     open the dedicated search page (Meta+K on macOS; Ctrl+Shift+K is
//              not bound)
//   Esc        the ladder: close the help dialog when it is open, otherwise
//              close the open message, otherwise clear the selection, otherwise
//              the browser default
//   ?          open/close the shortcut help dialog
//
// The ladder's order is the invariant: Esc always dismisses what is on top and
// never reaches past it, so closing the help leaves the selection alone and
// closing the message leaves the checked rows alone — a checked row and an open
// message are different intentions.
//
// Destructive keys — `d` (delete) and the reply/forward pair `r`/`f` — refuse to
// fire while a dialog or the composer owns the surface, which is the one state
// isTyping cannot see: a click on the composer's own chrome leaves focus on the
// page while a message is half-written. Refusing means leaving the key
// unprevented, so the browser's own meaning for it survives. Ordinary navigation
// and non-destructive keys keep working there.
//
// When the current view has no control for an action (for example delete on the
// list view, which only the opened message offers), the key still fires a
// `webmail:shortcut` CustomEvent on <body> with {action}, so the binding is
// observable and a later control can respond without touching this file. The
// bindings are documented in the keyboard-shortcuts template, rendered on /help
// and in the mail page's <dialog id="keyboard-help">.
(function () {
  "use strict";

  var INTERACTIVE = "a, button, summary, input, textarea, select, [contenteditable]";

  function isTyping(el) {
    if (!el || !el.tagName) return false;
    if (el.isContentEditable) return true;
    return el.tagName === "INPUT" || el.tagName === "TEXTAREA" || el.tagName === "SELECT";
  }

  function rows() {
    return Array.prototype.slice.call(document.querySelectorAll("[data-message-row]"));
  }

  function selectedIndex(list) {
    for (var i = 0; i < list.length; i++) {
      if (list[i].classList.contains("selected")) return i;
    }
    return -1;
  }

  // select makes row `index` the current row. It carries the visual selection
  // (the .selected class) and its message link takes DOM focus, so assistive
  // technology reads the row the cursor is on the way it reads any focused
  // control, and Enter works as the browser's own activation of a link. An
  // ordinary table row is not a grid cell, so aria-selected does not apply to it
  // and is not set at all; the class plus the focused link carry the state.
  // The index is clamped, so the cursor stops at either end of the list.
  function select(list, index) {
    if (!list.length) return;
    var next = Math.max(0, Math.min(list.length - 1, index));
    list.forEach(function (row, i) {
      row.classList.toggle("selected", i === next);
    });
    var row = list[next];
    var link = row.querySelector(".message-link");
    // Focus without scrolling, then scroll the whole row into view: a row taller
    // than the viewport would otherwise leave the list showing only the link.
    if (link) link.focus({ preventScroll: true });
    row.scrollIntoView({ block: "nearest" });
  }

  function openSelected() {
    var list = rows();
    if (!list.length) return;
    var index = selectedIndex(list);
    var row = list[index >= 0 ? index : 0];
    var link = row.querySelector(".message-link");
    if (link) link.click();
  }

  // closeMessage dismisses the opened message by activating the Back control the
  // message view already renders, which the server wires to the folder it came
  // from. Like every binding here it clicks a real htmx control, so closing has
  // one implementation and this file issues no request of its own. It reports
  // whether a message was open, so Esc can tell whether it had something to
  // dismiss before it moves down the ladder.
  function closeMessage() {
    var back = document.querySelector("#message-view .message-back");
    if (!back) return false;
    back.click();
    return true;
  }

  // activate clicks the control for action, or announces the shortcut when the
  // current view offers none. Returns whether a control was found.
  function activate(action) {
    var el = document.querySelector('[data-shortcut-action="' + action + '"]');
    if (el) {
      el.click();
      return true;
    }
    document.body.dispatchEvent(
      new CustomEvent("webmail:shortcut", { detail: { action: action }, bubbles: true })
    );
    return false;
  }

  // moveToAttention moves messages into one attention folder (D28). The opened
  // message has its own control, which posts its single UID; the list has no open
  // message, so the key submits the action bar's hidden attention button, which
  // posts the whole selection (one UID MOVE for the set). With neither — an empty
  // list, or a view that offers no attention control — the key dispatches the
  // observable webmail:shortcut event like every other unbound action.
  function moveToAttention(action) {
    var control = document.querySelector('[data-shortcut-action="' + action + '"]');
    if (control) {
      control.click();
      return true;
    }
    var bar = actionBar();
    var submit = document.querySelector('[data-attention-submit="' + action + '"]');
    if (bar && !bar.hidden && submit) {
      submit.click();
      return true;
    }
    document.body.dispatchEvent(
      new CustomEvent("webmail:shortcut", { detail: { action: action }, bubbles: true })
    );
    return false;
  }

  // toggleSelection asks static/selection.js to flip the focused row's checkbox.
  // The row is the one j/k selected, or the first row when the user has not
  // moved yet, so `x` works on a fresh list without a pointer.
  function toggleSelection() {
    var list = rows();
    if (!list.length) return;
    var index = selectedIndex(list);
    var row = list[index >= 0 ? index : 0];
    document.body.dispatchEvent(
      new CustomEvent("webmail:selection-toggle", { detail: { row: row }, bubbles: true })
    );
  }

  // actionBar returns the list's action bar, or null when this view has none.
  function actionBar() {
    return document.querySelector("[data-bulk-actions]");
  }

  // focusActions moves focus to the bar's first control. A hidden bar (nothing
  // selected) has no control to reach, so the key does nothing there.
  function focusActions() {
    var bar = actionBar();
    if (!bar || bar.hidden) return false;
    var control = bar.querySelector("button:not([disabled]), a[href], select");
    (control || bar).focus();
    return true;
  }

  // clearSelection empties the selection through the same event the Clear button
  // uses. It reports whether there was a selection to clear, so Esc can fall
  // through to whatever else wants it when there is not.
  function clearSelection() {
    var bar = actionBar();
    if (!bar || bar.hidden) return false;
    document.body.dispatchEvent(new CustomEvent("webmail:selection-clear", { bubbles: true }));
    return true;
  }

  // focusQuickFilter moves the caret into the folder's quick filter, the
  // server-rendered field the list filters on. Views without one (an opened
  // message, the help page) leave the slash alone.
  function focusQuickFilter() {
    var field = document.getElementById("quick-filter-q");
    if (!field) return false;
    field.focus();
    return true;
  }

  // destructiveRefused reports whether the surface belongs to something else —
  // an open dialog, or the composer, whose own chrome is not a text field and so
  // slips past isTyping — and therefore refuses the destructive keys. The
  // composer's section carries id="compose" (templates/partials/compose.html),
  // which is the marker this reads; no extra state is written on <body>.
  function destructiveRefused() {
    if (document.querySelector("dialog[open]")) return true;
    return document.getElementById("compose") !== null;
  }

  // The native dialog owns its own focus trap, its own Esc and its own
  // backdrop; this file only opens it, closes it on a backdrop click, and
  // returns focus to where the user was. Focusing is restored from the native
  // close event so every way out of the dialog — the close button, Esc, the
  // backdrop — behaves the same.
  var helpReturnFocus = null;

  function helpDialog() {
    return document.getElementById("keyboard-help");
  }

  // closeHelp dismisses the help dialog and reports whether it was open, so Esc
  // can tell whether it had something to dismiss.
  function closeHelp() {
    var dialog = helpDialog();
    if (!dialog || !dialog.open) return false;
    dialog.close();
    return true;
  }

  // toggleHelp opens the help dialog, or closes it when it is already open.
  // Returns whether a dialog exists to toggle.
  function toggleHelp() {
    var dialog = helpDialog();
    if (!dialog) return false;
    if (closeHelp()) return true;
    helpReturnFocus = document.activeElement;
    dialog.showModal();
    return true;
  }

  // The close event does not bubble, so it is caught on the way down; a listener
  // on the document therefore survives the mail pane being re-rendered.
  document.addEventListener(
    "close",
    function (event) {
      if (!event.target || event.target.id !== "keyboard-help") return;
      var target = helpReturnFocus;
      helpReturnFocus = null;
      if (target && document.contains(target)) target.focus();
    },
    true
  );

  // A click on the backdrop lands on the <dialog> element itself rather than on a
  // node inside its panel, so that is what distinguishes it from a click on the
  // content.
  document.addEventListener("click", function (event) {
    var dialog = helpDialog();
    if (!dialog || event.target !== dialog) return;
    closeHelp();
  });

  document.addEventListener("keydown", function (event) {
    if (event.defaultPrevented) return;
    // Ctrl+K (Meta+K on macOS) opens the dedicated search page (D30). It is
    // handled before the modifier guard below, which drops every other modified
    // key, and it stays quiet while the user is typing so a text field keeps the
    // key. Ctrl+Shift+K is deliberately not bound.
    if ((event.ctrlKey || event.metaKey) && !event.altKey && !event.shiftKey && (event.key === "k" || event.key === "K")) {
      if (isTyping(event.target)) return;
      event.preventDefault();
      window.location.assign("/mail/search");
      return;
    }
    if (event.ctrlKey || event.metaKey || event.altKey) return;
    if (isTyping(event.target)) return;

    var key = event.key;
    // Let a focused control handle Enter itself.
    if (key === "Enter" && event.target.closest && event.target.closest(INTERACTIVE)) return;

    // An open help dialog owns the keyboard: the page underneath must not react
    // to a key the user pressed inside it. Only `?` (toggle) and Esc (close)
    // pass through, and this return does not preventDefault, so every other key
    // keeps whatever meaning the dialog or the browser gives it.
    var dialog = helpDialog();
    if (dialog && dialog.open && key !== "Escape" && key !== "?") return;

    switch (key) {
      case "j":
        select(rows(), selectedIndex(rows()) + 1);
        break;
      case "k":
        select(rows(), selectedIndex(rows()) - 1);
        break;
      case "o":
      case "Enter":
        openSelected();
        break;
      case "r":
        // Destructive keys yield to a dialog or the composer; `return` rather than
        // `break` leaves the key unprevented, so the browser keeps its own meaning.
        if (destructiveRefused()) return;
        activate("reply");
        break;
      case "d":
        if (destructiveRefused()) return;
        activate("delete");
        break;
      case "f":
        if (destructiveRefused()) return;
        activate("forward");
        break;
      case "s":
        activate("flag");
        break;
      case "l":
        moveToAttention("reply-later");
        break;
      case "a":
        moveToAttention("set-aside");
        break;
      case "x":
        toggleSelection();
        break;
      case ";":
        focusActions();
        break;
      case "/":
        if (!focusQuickFilter()) return;
        break;
      case "Escape":
        // Whatever is on top goes first: an open help dialog closes and leaves
        // the selection underneath untouched, because Esc there means "dismiss
        // this modal". The open message is the next rung — reading one is the
        // common state, so Esc must reach it — and it too leaves the selection
        // alone. The selection is the last rung. With none of them, nothing here
        // claims the key and the browser keeps its own meaning.
        if (dialog && dialog.open) {
          closeHelp();
          break;
        }
        if (closeMessage()) break;
        if (!clearSelection()) return;
        break;
      case "?":
        if (!toggleHelp()) return;
        break;
      default:
        return;
    }
    event.preventDefault();
  });
  // The footer's mode bar is the keymap drawn (v1.9 ticket 05, ADR-0018
  // decision 5). Its badge and hint pairs are server-rendered for every mode;
  // this file only reveals the group whose data-mode-group matches the surface
  // the server says it rendered. The mode itself is read back out of the
  // document on every sync — it lives on the root of the fragment an htmx swap
  // replaces — so the bar holds no state of its own and cannot drift from the
  // page it describes. The nav element itself is looked up again on every sync
  // for the same reason: a history restore swaps the whole body.

  // currentMode is the mode the rendered surface names, or "" when it names
  // none (the login and error surfaces), which leaves the bar hidden: there is
  // no keymap there to draw.
  function currentMode() {
    var el = document.querySelector("#main [data-mode]");
    return el ? el.getAttribute("data-mode") || "" : "";
  }

  function syncModeBar() {
    var bar = document.querySelector(".mode-bar");
    if (!bar) return;
    var mode = currentMode();
    var groups = bar.querySelectorAll("[data-mode-group]");
    var found = false;
    for (var i = 0; i < groups.length; i++) {
      var on = mode !== "" && groups[i].getAttribute("data-mode-group") === mode;
      groups[i].hidden = !on;
      found = found || on;
    }
    bar.hidden = !found;
  }

  // A click on a hint presses its key: the same keydown the physical key
  // raises, dispatched from the document, so the keydown handler above is the
  // code that runs. The button is the key, never a second implementation of it.
  document.addEventListener("click", function (event) {
    var hint = event.target.closest && event.target.closest("[data-mode-key]");
    if (!hint) return;
    var key = hint.getAttribute("data-mode-key");
    if (!key) return;
    event.preventDefault();
    document.dispatchEvent(new KeyboardEvent("keydown", { key: key, bubbles: true, cancelable: true }));
  });

  // A swap replaces the pane the mode lives on, so the bar is re-read when one
  // settles. Listening on the document survives the pane that was replaced.
  document.addEventListener("htmx:after:swap", syncModeBar);
  syncModeBar();
})();
