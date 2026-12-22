// Auto-height reporting for embedded booking pages (?embed=1).
// Posts the page's content height to the parent window, strictly targeting
// origins configured in [embed] allowed_origins (never "*").
(function () {
  try {
    if (window.parent === window) return;
    var el = document.currentScript || document.querySelector("script[data-origins]");
    var raw = el && el.getAttribute("data-origins");
    if (!raw) return;
    var allowed = raw.split(/\s+/).filter(Boolean);
    if (allowed.length === 0) return;

    var key = "penciled_embed_origin";
    var targets = null;
    if (document.referrer) {
      try {
        var refOrigin = new URL(document.referrer).origin;
        if (allowed.indexOf(refOrigin) !== -1) {
          targets = [refOrigin];
          try { sessionStorage.setItem(key, refOrigin); } catch (_) {}
        }
      } catch (_) {}
    }
    if (!targets) {
      try {
        var saved = sessionStorage.getItem(key);
        if (saved && allowed.indexOf(saved) !== -1) targets = [saved];
      } catch (_) {}
    }
    if (!targets) targets = allowed;

    var root = document.querySelector(".page-public") || document.body;
    var last = 0;
    function measure() {
      if (!root) return 0;
      var h = Math.ceil(root.getBoundingClientRect().height);
      if (h <= 0) h = Math.ceil(document.body.scrollHeight);
      return h;
    }
    function send() {
      var h = measure();
      if (h <= 0 || h === last) return;
      last = h;
      var msg = { type: "penciled:resize", height: h };
      for (var i = 0; i < targets.length; i++) {
        window.parent.postMessage(msg, targets[i]);
      }
    }

    send();
    window.addEventListener("load", send);
    window.addEventListener("resize", send);
    if (typeof ResizeObserver === "function" && root) {
      new ResizeObserver(send).observe(root);
    }
  } catch (_) {}
})();
