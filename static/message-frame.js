// Message frame helpers. Message HTML renders in a sandboxed iframe
// (sandbox="", so no allow-scripts, allow-same-origin or allow-forms). Without
// allow-same-origin the frame is an opaque origin and the parent cannot read its
// document, so this script does what the parent side can:
//   - fit the frame's height from the frame document when the browser exposes it
//     (same-origin) and otherwise leave the CSS height in place;
//   - confirm before following a link the sanitizer marked data-external, when
//     the frame document is reachable. The sandbox already blocks top-level
//     navigation and popups, so an external link cannot leave unnoticed.
// Live auto-fit and the in-frame confirm dialog need the frame document and are
// exercised by the manual smoke check (ticket 27).

const frameDocument = (frame) => {
  try {
    return frame.contentDocument; // null for an opaque-origin sandbox
  } catch (_) {
    return null;
  }
};

const fitFrame = (frame) => {
  const doc = frameDocument(frame);
  if (!doc || !doc.documentElement) return;
  frame.style.height = doc.documentElement.scrollHeight + "px";
};

const confirmExternal = (event) => {
  const link = event.target.closest && event.target.closest("a[data-external]");
  if (!link) return;
  const dest = link.getAttribute("href") || "";
  if (!window.confirm("This link leaves the webmail and opens:\n" + dest)) {
    event.preventDefault();
  }
};

const bindFrame = (frame) => {
  fitFrame(frame);
  const doc = frameDocument(frame);
  if (!doc) return;
  doc.addEventListener("click", confirmExternal);
  frame.addEventListener("load", () => fitFrame(frame));
};

const bindMessageFrames = () => {
  document.querySelectorAll("iframe[data-message-frame]").forEach(bindFrame);
};

document.addEventListener("DOMContentLoaded", bindMessageFrames);
// htmx swaps the message pane without a page reload; rebind after each swap.
document.body.addEventListener("htmx:after:swap", bindMessageFrames);
