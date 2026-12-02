// The app bar's session menu (v2.0 ticket 08b): the one compact control a phone
// gets in place of the inline identity and Sign out.
//
// The menu is a native <details>, so opening and closing need nothing from this
// file: Enter and Space toggle it, and the browser derives the disclosure's
// expanded state from `open`. Two things a bare <details> does not do are added
// here, both on the bar's own element and nothing else:
//
//   - Escape closes it and returns focus to the summary. A <details> has no
//     light dismiss of its own (this Chromium has no `closedby` support either),
//     so without this the only way out of the menu would be to tap its control
//     again. The key is swallowed once the menu has handled it: an open menu is
//     the topmost thing on screen, so the page underneath must not also act on
//     that Escape — static/keyboard.js's ladder is installed on the same target
//     and its first rung would otherwise close the open message behind the menu.
//   - aria-expanded on the summary is kept in step with `open`, so the stated
//     attribute is never stale for a reader that takes the attribute rather than
//     the native state. The template renders it "false" for the closed menu every
//     page load starts with.
//
// The header is outside #main and every htmx target, so nothing here has to
// survive a swap, and nothing here touches the focus static/ui.js places after
// one: this file only reacts to a key the menu is open for and to the menu's own
// toggle.
(function () {
  "use strict";

  var MENU = ".app-bar-menu";

  // expanded states on the summary the open attribute's own state.
  function sync(details) {
    var summary = details.querySelector("summary");
    if (!summary) return;
    if (details.open) summary.setAttribute("aria-expanded", "true");
    else summary.setAttribute("aria-expanded", "false");
  }

  function menuOf(node) {
    return node && node.closest ? node.closest(MENU) : null;
  }

  // close shuts the menu and puts focus back on the control that opened it, so a
  // keyboard user is where they were rather than at the top of the document.
  function close(details) {
    details.open = false;
    sync(details);
    var summary = details.querySelector("summary");
    if (summary) summary.focus();
  }

  // Escape is read in the capture phase: the menu is the topmost thing on screen
  // while it is open, so it claims the key before the page's own ladder sees it.
  document.addEventListener(
    "keydown",
    function (event) {
      if (event.key !== "Escape") return;
      var menus = document.querySelectorAll(MENU + "[open]");
      if (!menus.length) return;
      event.preventDefault();
      event.stopPropagation();
      close(menus[menus.length - 1]);
    },
    true,
  );

  // The disclosure is the state; the attribute follows it. Delegated, because a
  // toggle does not bubble but does capture.
  document.addEventListener(
    "toggle",
    function (event) {
      var details = menuOf(event.target);
      if (details) sync(details);
    },
    true,
  );
})();
