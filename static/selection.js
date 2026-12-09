// Selection state for the message list.
//
// The selection is ephemeral UI state, so it lives here and in the DOM only: a
// Set of the selected UIDs, and the checked boxes the user can see. Nothing is
// posted from this file — the list's form does that, with the checked boxes as
// its uid fields — and there is no other store, no router and no framework
// (ADR-0017).
//
// The Set survives a swap. After htmx settles, the boxes the new list rendered
// are re-checked for the UIDs still in the set and the UIDs that are gone are
// dropped, so a realtime out-of-band refresh keeps a selection the user made and
// a paged, deleted or filtered row cannot linger in it. The count and the bar's
// visibility follow the Set, and every change of count is announced through
// #announce-polite.
//
// A UID only means something inside one folder, so the set is bound to the
// folder it was made in (D14): the list root carries that folder as
// `data-folder`, the folder is recorded when the set becomes non-empty, and a
// list rendered for another folder clears the set before anything syncs. A
// second folder that happens to reuse a UID therefore starts unchecked instead
// of inheriting a selection whose Flag would act on the wrong message.
//
// static/keyboard.js drives this file through the two events it listens for, so
// `x` and Esc activate the same code paths as the checkbox and the Clear button:
//
//   squaresphere:selection-toggle  { row } toggles the row element's checkbox
//   squaresphere:selection-clear         empties the selection
(function () {
  "use strict";

  var BAR = "[data-bulk-actions]";
  var COUNT = "[data-bulk-count]";
  var BOX = "#bulk-form input[name='uid']";
  var LIST = "message-list";
  var POLITE = "announce-polite";

  // Selected UIDs, as the checkbox values the form posts.
  var selected = new Set();

  // folder is the list folder the set belongs to, or null while nothing is
  // selected. It is read from the list root's data-folder.
  var folder = null;

  // announced is the count last sent to the live region, so a swap that changes
  // nothing — every realtime poll that carries no new mail — stays silent.
  var announced = 0;

  function list() {
    return document.getElementById(LIST);
  }

  function bar() {
    return document.querySelector(BAR);
  }

  function boxes() {
    return Array.prototype.slice.call(document.querySelectorAll(BOX));
  }

  // listFolder is the folder the list on screen belongs to, or null when the
  // marker is absent (or there is no list on screen at all).
  function listFolder() {
    var el = list();
    return el ? el.getAttribute("data-folder") : null;
  }

  // guard drops a selection made in a different folder. A UID is only unique
  // within its mailbox, so the set, the count and the bar belong to one folder
  // and must not carry over to another. A swap that leaves no list on screen — an
  // opened message, the delete confirmation — keeps the set: the rows are not
  // gone, the list is just not rendered.
  function guard() {
    if (selected.size === 0) {
      folder = null;
      return;
    }
    if (!list()) return;
    if (folder !== null && folder !== listFolder()) {
      selected.clear();
      folder = null;
    }
  }

  function announce(text) {
    var region = document.getElementById(POLITE);
    if (region) region.textContent = text;
  }

  // sync writes the set into the DOM: each visible box's checked state, the
  // count, the bar's visibility, and the announcement when the count changed.
  function sync() {
    var el = bar();
    if (!el) return;
    boxes().forEach(function (box) {
      box.checked = selected.has(box.value);
    });
    var count = el.querySelector(COUNT);
    if (count) count.textContent = selected.size + " selected";
    el.hidden = selected.size === 0;
    if (selected.size !== announced) {
      announced = selected.size;
      announce(selected.size + " selected");
    }
  }

  // prune drops the UIDs the list no longer shows. A swap that removed the list
  // altogether — an opened message, the delete confirmation — keeps the
  // selection: the rows are not gone, the list is just not on screen, and coming
  // back to it restores the checks.
  function prune() {
    if (!list()) return;
    var present = new Set(
      boxes().map(function (box) {
        return box.value;
      })
    );
    selected.forEach(function (uid) {
      if (!present.has(uid)) selected.delete(uid);
    });
    if (selected.size === 0) folder = null;
  }

  // clear empties the selection and returns focus to the list, because the bar
  // that held it is now hidden.
  function clear() {
    selected.clear();
    folder = null;
    sync();
    var target = list();
    if (target) {
      target.setAttribute("tabindex", "-1");
      target.focus();
    }
  }

  // A checkbox the user activated is the source of truth for that UID; the
  // Set follows it rather than the other way round.
  document.addEventListener("change", function (event) {
    var box = event.target;
    if (!box || box.name !== "uid" || box.type !== "checkbox") return;
    if (!box.form || box.form.id !== "bulk-form") return;
    guard();
    if (box.checked) {
      // The first check records the folder the set belongs to.
      if (selected.size === 0) folder = listFolder();
      selected.add(box.value);
    } else {
      selected.delete(box.value);
    }
    if (selected.size === 0) folder = null;
    sync();
  });

  document.addEventListener("click", function (event) {
    var control = event.target.closest && event.target.closest("[data-bulk-clear]");
    if (control) clear();
  });

  document.addEventListener("squaresphere:selection-toggle", function (event) {
    var row = (event.detail || {}).row;
    if (!row) return;
    var box = row.querySelector("input[name='uid']");
    if (box) box.click();
  });

  document.addEventListener("squaresphere:selection-clear", clear);

  document.addEventListener("htmx:after:settle", function () {
    guard();
    prune();
    sync();
  });
})();
