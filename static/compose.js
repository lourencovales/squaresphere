// Compose upload progress. htmx reports upload progress on the element that
// started the request; surface it on the compose form's progress bar and hide
// the bar once the request finishes either way.
document.body.addEventListener("htmx:xhr:progress", function (event) {
  const bar = document.getElementById("upload-progress");
  if (!bar || !event.detail.lengthComputable || event.detail.total === 0) return;
  bar.hidden = false;
  bar.value = Math.round((event.detail.loaded / event.detail.total) * 100);
});

document.body.addEventListener("htmx:afterRequest", function () {
  const bar = document.getElementById("upload-progress");
  if (!bar) return;
  bar.hidden = true;
  bar.value = 0;
});
