// First-run setup: preselect the browser's time zone when it is one of the
// choices. Without JavaScript the select keeps the zone the server chose.
(function () {
  var select = document.querySelector("select[data-guess-zone]");
  if (!select || typeof Intl === "undefined") return;
  var zone = "";
  try {
    zone = Intl.DateTimeFormat().resolvedOptions().timeZone || "";
  } catch (e) {
    return;
  }
  for (var i = 0; i < select.options.length; i++) {
    if (select.options[i].value === zone) {
      select.selectedIndex = i;
      return;
    }
  }
})();
