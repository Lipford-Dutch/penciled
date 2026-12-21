// Progressive time zone detection for public meeting pickers.
// When no ?tz= query parameter is present, sets it from the browser's time zone
// if it differs from the zone already rendered by the server.
(function () {
  try {
    var params = new URLSearchParams(window.location.search);
    if (params.has("tz")) return;
    var tz = Intl.DateTimeFormat().resolvedOptions().timeZone;
    if (!tz) return;
    var el = document.currentScript || document.querySelector("script[data-tz]");
    var current = el && el.getAttribute("data-tz");
    if (current && tz === current) return;
    params.set("tz", tz);
    var url = window.location.pathname + "?" + params.toString() + window.location.hash;
    window.location.replace(url);
  } catch (_) {
    // Keep server-rendered times if Intl or URLSearchParams is unavailable.
  }
})();
