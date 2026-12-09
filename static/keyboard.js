// Keyboard navigation for the mailbox.
//
// Every shortcut activates an existing htmx-enabled control rather than issuing
// its own request, so the server-rendered markup stays the single source of
// truth for what a key does:
//
//   j / k      make the next / previous message row current: the row takes the
//              visual selection and its .message-link takes DOM focus. While a
//              message is open and the list is gone (the list and the reader
//              never share the pane), the keys walk the read view's rendered
//              Previous/Next links instead, and fall through untouched when the
//              view has no neighbours — the mode bar hides the hints there, so
//              it never names a key that does nothing.
//   o / Enter  open the current message (o clicks its .message-link; Enter on a
//              focused link is the browser's own activation)
//   r          reply   (clicks [data-shortcut-action="reply"])
//   d          delete  (clicks the action bar's Delete for a checked set, else
//              [data-shortcut-action="delete"])
//   f          forward (clicks [data-shortcut-action="forward"])
//   s          flag    (clicks [data-shortcut-action="flag"])
//   l          move to Reply Later (the checked rows, else the opened message's
//              own control)
//   a          move to Set Aside, by the same rule
//   x          toggle the focused row's selection (dispatches
//              squaresphere:selection-toggle for static/selection.js)
//   ;          focus the list's action bar ([data-bulk-actions])
//   /          open the search page (the pane's Search control, which scopes
//              it to the current folder); claimed on every surface, because
//              Firefox opens its own quick-find bar on / when the key is left
//              unprevented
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
// An open dialog owns the keyboard, and the page has one place that knows it:
// static/dialog-guard.js counts the modals marked `data-dialog-guard`, and this
// file asks its active(). Only Esc and `?` pass while one is open, so a key
// pressed inside a modal cannot act on the page underneath it, and a second
// dialog needs no gate of its own here.
//
// Destructive keys — `d` (delete) and the reply/forward pair `r`/`f` — refuse to
// fire while a dialog or the composer owns the surface, which is the one state
// isTyping cannot see: a click on the composer's own chrome leaves focus on the
// page while a message is half-written. Refusing means leaving the key
// unprevented, so the browser's own meaning for it survives. Ordinary navigation
// and non-destructive keys keep working there.
//
// Every mail action resolves its target in one order, which is written down
// beside the binding table (internal/web/shortcuts.go) and rendered in the help:
// the checked rows win, so an action applies to exactly the set the user checked;
// with nothing checked the opened message's own control applies, and that message
// is never added to the set or substituted for it. The list and the reader never
// share the pane, so on the message view the message's controls are the only
// target there is — rule three, not an exception to it. `l` and `a` used to prefer
// the opened message over the selection; they now resolve like every other mail
// action.
//
// When the current view has no control for an action (for example delete on the
// list view with nothing checked, which offers only the set's own Delete), the key
// still fires a `squaresphere:shortcut` CustomEvent on <body> with {action}, so the
// binding is observable and a later control can respond without touching this
// file. It never falls back to a message the user did not target. The
// bindings are documented in the keyboard-shortcuts template, rendered in the
// <dialog id="keyboard-help"> every page carries.
(function () {
  "use strict";

  var INTERACTIVE = "a, button, summary, input, textarea, select, [contenteditable]";

  // NON_TEXT_INPUT_TYPES lists the input types that are controls rather than
  // typing surfaces: checking rows leaves focus on a checkbox, and the keys
  // that act on the checked set must still fire from there. Anything not in
  // the list (and any unknown type) is treated as text, the conservative
  // reading.
  var NON_TEXT_INPUT_TYPES = " checkbox radio button submit reset image file range color hidden";

  function isTyping(el) {
    if (!el || !el.tagName) return false;
    if (el.isContentEditable) return true;
    if (el.tagName === "TEXTAREA" || el.tagName === "SELECT") return true;
    if (el.tagName === "INPUT") {
      return NON_TEXT_INPUT_TYPES.indexOf(" " + (el.type || "text").toLowerCase() + " ") < 0;
    }
    return false;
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

  // openNeighbor walks to the adjacent message while one is open: the read view
  // renders Previous/Next links when neighbours exist, and the keys click the
  // real htmx control the server rendered — one implementation, no request of
  // its own. It reports whether the view offered that neighbour, so j/k can
  // fall through untouched (the browser keeps the key) when it did not.
  function openNeighbor(direction) {
    var link = document.querySelector("#message-view .message-" + direction);
    if (!link) return false;
    link.click();
    return true;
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

  // BULK_CONTROL names the action bar's control for each action that can take a
  // whole checked set: the bar's own Delete, which opens the confirmation for the
  // checked boxes, and the two hidden attention submits, which post the whole form
  // as one UID MOVE. Flag is absent because the bar offers Flag and Unflag as two
  // explicit buttons and one toggle key cannot choose between them for a mixed set;
  // reply and forward are absent because they take one message each. Absent means
  // the action has no set-side target, never that it falls back to the message that
  // happens to be open.
  var BULK_CONTROL = {
    delete: ".bulk-delete",
    "reply-later": '[data-attention-submit="reply-later"]',
    "set-aside": '[data-attention-submit="set-aside"]',
  };

  // hasCheckedRows reports whether the user has rows checked. The boxes are the
  // truth: static/selection.js writes its set into them on every sync, and they are
  // the form's uid fields, so a control inside #bulk-form posts exactly this set.
  function hasCheckedRows() {
    return document.querySelector("#bulk-form input[name='uid']:checked") !== null;
  }

  // bulkControl returns the action bar's control for action, or null when the bar
  // is hidden (nothing checked) or carries no control for that action.
  function bulkControl(action) {
    var bar = actionBar();
    var selector = BULK_CONTROL[action];
    if (!bar || bar.hidden || !selector) return null;
    return bar.querySelector(selector);
  }

  // actionTarget resolves the control a mail action acts through, in the order the
  // help documents: the checked rows win, so a checked set is targeted exactly and
  // the opened message is never added to it or put in its place; only with nothing
  // checked does the opened message's own control apply. A view that offers neither
  // returns null, and the key announces itself instead of guessing.
  function actionTarget(action) {
    if (hasCheckedRows()) return bulkControl(action);
    return document.querySelector('[data-shortcut-action="' + action + '"]');
  }

  // activate clicks the target control for action, or announces the shortcut when
  // the current view offers none. Returns whether a control was found.
  function activate(action) {
    var el = actionTarget(action);
    if (el) {
      el.click();
      return true;
    }
    document.body.dispatchEvent(
      new CustomEvent("squaresphere:shortcut", { detail: { action: action }, bubbles: true })
    );
    return false;
  }

  // moveToAttention is the attention key's entry point (D28). It resolves through
  // activate, so `a` acts on the checked set when there is one — the bar's
  // submit posts the whole form as one UID MOVE — and falls back to the opened
  // message's own control only when nothing is checked.
  function moveToAttention(action) {
    return activate(action);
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
      new CustomEvent("squaresphere:selection-toggle", { detail: { row: row }, bubbles: true })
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
    document.body.dispatchEvent(new CustomEvent("squaresphere:selection-clear", { bubbles: true }));
    return true;
  }

  // dialogsActive reports whether a modal dialog is open, through the page's one
  // dialog counter (static/dialog-guard.js). A page that failed to load the
  // guard reads as "no dialog open", which is the same behaviour this file had
  // before the counter existed.
  function dialogsActive() {
    return window.squaresphere && window.squaresphere.dialogs ? window.squaresphere.dialogs.active() : false;
  }

  // destructiveRefused reports whether the surface belongs to something else —
  // an open dialog, or the composer, whose own chrome is not a text field and so
  // slips past isTyping — and therefore refuses the destructive keys. The
  // composer's section carries id="compose" (templates/partials/compose.html),
  // which is the marker this reads; no extra state is written on <body>.
  function destructiveRefused() {
    if (dialogsActive()) return true;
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

  // pickerShown remembers the Move select whose dropdown this script opened with
  // showPicker, until a change, a blur or a keydown elsewhere ends it. While a
  // select's dropdown is open, Enter belongs to it — it chooses the highlighted
  // option — and this script must not open it again on top, whichever browser
  // delivers that keydown to the page (Chrome dispatches none while the popup
  // is up; Firefox may).
  var pickerShown = null;

  document.addEventListener("change", function (event) {
    if (event.target === pickerShown) pickerShown = null;
  });
  document.addEventListener("focusout", function (event) {
    if (event.target === pickerShown) pickerShown = null;
  });

  document.addEventListener("keydown", function (event) {
    if (event.defaultPrevented) return;
    if (pickerShown && event.target !== pickerShown) pickerShown = null;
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
    // Enter on a focused control is the control's own activation. The Move
    // select is the exception: browsers disagree on Enter for a closed dropdown
    // (Firefox does nothing at all, Chrome opens the menu), and open-on-Enter
    // is what a keyboard user expects from the key that activates everything
    // else on the bar. showPicker shows the native picker where the platform
    // has it (Firefox 122+, Chromium, Safari); a browser without it, or a call
    // the platform refuses, leaves Enter whatever the browser makes of it.
    if (key === "Enter") {
      var move = event.target.closest && event.target.closest(".bulk-move-dest");
      if (move && typeof move.showPicker === "function" && move !== pickerShown) {
        event.preventDefault();
        try {
          move.showPicker();
          pickerShown = move;
        } catch (ignored) {
          // NotAllowedError without transient activation, InvalidStateError on
          // a control the user cannot modify: without the open, a prevented
          // Enter on a select is exactly what Firefox gave before.
        }
        return;
      }
      if (event.target.closest && event.target.closest(INTERACTIVE)) return;
    }

    // An open dialog owns the keyboard: the page underneath must not react to a
    // key the user pressed inside it, whichever modal it is. Only `?` (toggle)
    // and Esc (close) pass through, and this return does not preventDefault, so
    // every other key keeps whatever meaning the dialog or the browser gives it.
    if (dialogsActive() && key !== "Escape" && key !== "?") return;

    switch (key) {
      case "j":
        if (rows().length) {
          select(rows(), selectedIndex(rows()) + 1);
          break;
        }
        // No list on the surface: the read view's rendered neighbour, or
        // nothing. Returning leaves the key unprevented so a neighbourless view
        // keeps the browser's own meaning for it.
        if (!openNeighbor("next")) return;
        break;
      case "k":
        if (rows().length) {
          select(rows(), selectedIndex(rows()) - 1);
          break;
        }
        if (!openNeighbor("prev")) return;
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
        // The search convention (Gmail, GitHub): / opens the search page.
        // It activates the pane's own Search control where one is rendered,
        // so the folder the user is in scopes the search, and falls back to
        // the search route on surfaces without the action row — the same
        // destination Ctrl+K names. Firefox binds / to its own quick-find
        // bar, so the key is claimed on every surface either way; typing a
        // slash inside a field is unaffected (isTyping returned before the
        // switch).
        var searchLink = document.querySelector(".mail-search-link");
        if (searchLink) {
          searchLink.click();
        } else {
          window.location.assign("/mail/search");
        }
        break;
      case "Escape":
        // Whatever is on top goes first: an open help dialog closes and leaves
        // the selection underneath untouched, because Esc there means "dismiss
        // this modal". The open message is the next rung — reading one is the
        // common state, so Esc must reach it — and it too leaves the selection
        // alone. The selection is the last rung. With none of them, nothing here
        // claims the key and the browser keeps its own meaning. The first rung is
        // keyed to the help dialog itself, not to any modal: another dialog owns
        // its own Esc, so this must not close something the user did not open.
        var dialog = helpDialog();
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

  function syncModeBar() {
    var bar = document.querySelector(".mode-bar");
    if (!bar) return;
    var root = document.querySelector("#main [data-mode]");
    var mode = root ? root.getAttribute("data-mode") || "" : "";
    // The read view declares which neighbours it rendered (data-message-nav on
    // its root), so the bar's neighbour hints show only where the key has a
    // control to click — the never-name-a-dead-key rule, per hint rather than
    // per mode.
    var nav = root ? root.getAttribute("data-message-nav") || "" : "";
    var navTokens = nav ? nav.split(" ") : [];
    var groups = bar.querySelectorAll("[data-mode-group]");
    var found = false;
    for (var i = 0; i < groups.length; i++) {
      var on = mode !== "" && groups[i].getAttribute("data-mode-group") === mode;
      groups[i].hidden = !on;
      if (on) {
        var hints = groups[i].querySelectorAll("[data-nav]");
        for (var h = 0; h < hints.length; h++) {
          hints[h].hidden = navTokens.indexOf(hints[h].getAttribute("data-nav")) < 0;
        }
      }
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
