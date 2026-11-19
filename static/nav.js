// Mobile-shell adjustments, applied once the deferred script runs (the document
// is parsed by then), again after every swap, and again whenever the viewport
// crosses the breakpoint — because a swap can replace what we shaped, and a
// phone can be rotated without loading a page.
//
// Two parts of the shell ship in their wide-screen shape and are narrowed here:
// the quick filter renders <details open>, so desktop keeps the criteria on
// screen with no summary and no click, and the folder pane renders as a vertical
// list whose selected entry may sit outside the horizontal strip on a phone.
// Both stay usable with JS off: the phone then gets the open criteria and a
// strip that starts at its first chip.
(function () {
  "use strict";

  var NARROW = "(max-width: 48rem)";
  var narrow = window.matchMedia(NARROW);

  // collapse closes a disclosure the wide markup renders open. A summary the
  // user opened is left alone: a quick-filter refinement re-renders the list
  // under .list-filters, and closing the chips they just ticked under them would
  // take their own control away. data-filter-active is the server's own claim
  // that a filter is in force, which counts as the same intent.
  function collapse(details) {
    if (!details) return;
    if (details.dataset.openByUser || details.hasAttribute("data-filter-active")) return;
    if (details.open) details.open = false;
  }

  // shape renders the disclosure the current width asks for. Below the
  // breakpoint that is the phone's closed row; above it the summary is display:
  // none, so the block must simply be open — there is no control to reopen a
  // closed one, and opening it here cannot fight a user who has no summary to
  // click. The user's remembered opening is a phone state and is dropped with
  // it.
  function shape() {
    var details = document.querySelector(".list-filters");
    if (!details) return;
    if (narrow.matches) {
      collapse(details);
      return;
    }
    delete details.dataset.openByUser;
    details.open = true;
  }

  // centerSelectedFolder brings the current folder into the middle of the strip.
  // A swap that replaced the strip leaves it scrolled to the start, so the
  // selected chip can be out of view.
  function centerSelectedFolder() {
    var selected = document.querySelector('.folder-list [aria-current="page"]');
    if (selected) selected.scrollIntoView({ block: "nearest", inline: "center" });
  }

  // replacedTheFolders reports whether a settled swap inserted the folder strip:
  // a folder switch replaces #main and does, a quick-filter refinement replaces
  // the message list alone and does not.
  function replacedTheFolders(node) {
    if (!node || !node.querySelector) return false;
    return node.matches("#folder-list") || node.querySelector("#folder-list") !== null;
  }

  // The user's own opening is remembered on the element, so it survives the
  // settle their click causes; a swap that replaces the element drops it and the
  // disclosure starts closed again. Only an opening is recorded, and only on a
  // phone — above the breakpoint there is no summary to open, so an opening
  // there is this file's own doing and must not read back as intent. Closing is
  // never undone here.
  document.addEventListener(
    "toggle",
    function (event) {
      var target = event.target;
      if (!target.matches || !target.matches(".list-filters")) return;
      if (target.open && narrow.matches) target.dataset.openByUser = "1";
    },
    true
  );

  shape();
  centerSelectedFolder();

  // A rotation crosses the breakpoint with no load and no swap, so the width
  // itself is a state to follow: back above it the criteria reappear, back below
  // it the phone's row returns.
  narrow.addEventListener("change", shape);

  document.addEventListener("htmx:after:settle", function (event) {
    shape();
    var nodes = (event.detail && event.detail.newContent) || [];
    if (nodes.some(replacedTheFolders)) centerSelectedFolder();
  });
})();
