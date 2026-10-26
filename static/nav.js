// Mobile-shell adjustments, applied once the deferred script runs (the document
// is parsed by then).
//
// Two parts of the shell ship in their wide-screen shape and are narrowed here:
// the search filters render <details open>, so desktop keeps the six-field row,
// and the folder pane renders as a vertical list whose selected entry may sit
// outside the horizontal strip on a phone. Both stay usable with JS off: the
// phone then gets the open filter form and a strip that starts at its first
// chip.
(function () {
  "use strict";

  var NARROW = "(max-width: 48rem)";

  function adjust() {
    if (!window.matchMedia(NARROW).matches) return;

    var filters = document.querySelector(".search-filters");
    if (filters) filters.open = false;

    var selected = document.querySelector('.folder-list [aria-current="page"]');
    if (selected) selected.scrollIntoView({ block: "nearest", inline: "center" });
  }

  adjust();
})();
