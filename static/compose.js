// A compose form that has sent successfully must not let a delayed autosave
// fire afterwards: the queued "input changed" trigger would otherwise re-save a
// draft of the message that was just transmitted.
document.body.addEventListener("htmx:before:request", function (event) {
  const action = event.detail && event.detail.ctx && event.detail.ctx.request.action;
  if (!action) return;
  const path = new URL(action, location.href).pathname;
  if (path !== "/compose/draft") return;
  const form = document.getElementById("compose");
  if (form && form.dataset.sent === "1") event.preventDefault();
});

document.body.addEventListener("htmx:after:request", function (event) {
  const ctx = event.detail && event.detail.ctx;
  if (!ctx || ctx.response.status >= 400) return;
  const path = new URL(ctx.request.action, location.href).pathname;
  if (path !== "/compose/send") return;
  const form = document.getElementById("compose");
  if (form) form.dataset.sent = "1";
});

// While a compose form is open it owns the message pane, so tell the realtime
// long poll to hold its swaps (X-Webmail-Composing) and leave the draft alone.
document.body.addEventListener("htmx:config:request", function (event) {
  if (document.getElementById("compose")) {
    event.detail.ctx.request.headers["X-Webmail-Composing"] = "1";
  }
});

// The native file input only shows a count, so the form lists the chosen
// attachments by name beside it. The form is swapped into #mail-pane after this
// script loads, so the handler is delegated from the document instead of bound
// to an input that does not exist yet.
document.addEventListener("change", function (event) {
  const input = event.target;
  if (!(input instanceof HTMLInputElement)) return;
  if (!input.matches("[data-compose-files]")) return;
  const list = input.form && input.form.querySelector("[data-compose-file-list]");
  if (!list) return;
  list.replaceChildren();
  const files = input.files;
  if (!files || files.length === 0) return;
  if (files.length > 1) {
    const count = document.createElement("li");
    count.className = "compose-file-count";
    count.textContent = files.length + " files selected";
    list.append(count);
  }
  for (const file of files) {
    const name = document.createElement("li");
    name.textContent = file.name;
    list.append(name);
  }
});
