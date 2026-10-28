// Keyboard navigation for the mailbox.
//
// Every shortcut activates an existing htmx-enabled control rather than issuing
// its own request, so the server-rendered markup stays the single source of
// truth for what a key does:
//
//   j / k      select the next / previous message row in the open list
//   o / Enter  open the selected message (clicks its .message-link)
//   r          reply   (clicks [data-shortcut-action="reply"])
//   d          delete  (clicks [data-shortcut-action="delete"])
//   f          forward (clicks [data-shortcut-action="forward"])
//   s          flag    (clicks [data-shortcut-action="flag"])
//   x          toggle the focused row's selection (dispatches
//              webmail:selection-toggle for static/selection.js)
//   ;          focus the list's action bar ([data-bulk-actions])
//   Esc        clear the selection, the first of the things it can dismiss
//   ?          show/hide the shortcut help
//
// When the current view has no control for an action (for example delete on the
// list view, which only the opened message offers), the key still fires a
// `webmail:shortcut` CustomEvent on <body> with {action}, so the binding is
// observable and a later control can respond without touching this file. The
// bindings are documented in the keyboard-shortcuts template, rendered on /help
// and in the mail page.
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

  function select(list, index) {
    if (!list.length) return;
    var next = Math.max(0, Math.min(list.length - 1, index));
    list.forEach(function (row, i) {
      var on = i === next;
      row.classList.toggle("selected", on);
      if (on) {
        row.setAttribute("aria-selected", "true");
        row.scrollIntoView({ block: "nearest" });
      } else {
        row.removeAttribute("aria-selected");
      }
    });
  }

  function openSelected() {
    var list = rows();
    if (!list.length) return;
    var index = selectedIndex(list);
    var row = list[index >= 0 ? index : 0];
    var link = row.querySelector(".message-link");
    if (link) link.click();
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

  function toggleHelp() {
    var help = document.querySelector(".keyboard-help");
    if (help && help.tagName === "DETAILS") help.open = !help.open;
  }

  document.addEventListener("keydown", function (event) {
    if (event.defaultPrevented || event.ctrlKey || event.metaKey || event.altKey) return;
    if (isTyping(event.target)) return;

    var key = event.key;
    // Let a focused control handle Enter itself.
    if (key === "Enter" && event.target.closest && event.target.closest(INTERACTIVE)) return;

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
        activate("reply");
        break;
      case "d":
        activate("delete");
        break;
      case "f":
        activate("forward");
        break;
      case "s":
        activate("flag");
        break;
      case "x":
        toggleSelection();
        break;
      case ";":
        focusActions();
        break;
      case "Escape":
        // The selection goes first; anything else Escape dismisses in a later
        // ticket is only reached when there was nothing selected.
        if (!clearSelection()) return;
        break;
      case "?":
        toggleHelp();
        break;
      default:
        return;
    }
    event.preventDefault();
  });
})();
