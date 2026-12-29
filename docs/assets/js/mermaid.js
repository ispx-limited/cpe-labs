/* Draws the page's ```mermaid blocks. The theme leaves them as source text.
   The library is fetched only on a page that has a diagram, and the source
   stays on the page if the library or a diagram fails. */
(function () {
  // Change the version and the hash together:
  // curl -s <src> | openssl dgst -sha384 -binary | base64
  var SRC = "https://cdn.jsdelivr.net/npm/mermaid@13.0.0/dist/mermaid.min.js";
  var INTEGRITY =
    "sha384-TxQHtmX41zT7+Usuq2Lc2q3Scx8O5jnvSSzQp9Gc4i6ikEsihcZ8gi3eLehP3b5F";

  var root = document.documentElement;
  var diagrams = [];
  var drawn = 0;

  function isDark() {
    return root.classList.contains("dark");
  }

  function load() {
    return new Promise(function (resolve, reject) {
      var script = document.createElement("script");
      script.src = SRC;
      script.integrity = INTEGRITY;
      script.crossOrigin = "anonymous";
      script.onload = resolve;
      script.onerror = function () {
        reject(new Error("could not load " + SRC));
      };
      document.head.appendChild(script);
    });
  }

  async function draw() {
    window.mermaid.initialize({
      startOnLoad: false,
      securityLevel: "strict",
      suppressErrorRendering: true,
      theme: isDark() ? "dark" : "neutral",
      fontFamily: getComputedStyle(document.body).fontFamily,
    });
    for (var diagram of diagrams) {
      try {
        var result = await window.mermaid.render(
          "ispx-mermaid-" + drawn++,
          diagram.source
        );
        diagram.figure.innerHTML = result.svg;
        // Mermaid sets the full width as max-width. On a small screen a wide
        // diagram stops shrinking at 40rem and scrolls.
        var svg = diagram.figure.querySelector("svg");
        if (svg.style.maxWidth) {
          svg.style.minWidth = "min(" + svg.style.maxWidth + ", 40rem)";
        }
        if (diagram.pre.isConnected) diagram.pre.replaceWith(diagram.figure);
      } catch (error) {
        console.error("mermaid:", error);
      }
    }
  }

  async function init() {
    document.querySelectorAll("pre.mermaid").forEach(function (pre) {
      var figure = document.createElement("div");
      figure.className = "ispx-mermaid";
      var code = pre.querySelector("code") || pre;
      diagrams.push({ pre: pre, figure: figure, source: code.textContent });
    });
    if (!diagrams.length) return;

    try {
      // Labels are measured as they are drawn, so the fonts come first.
      await Promise.all([load(), document.fonts.ready]);
    } catch (error) {
      console.error("mermaid:", error);
      return;
    }

    var dark = isDark();
    var drawing = draw();
    new MutationObserver(function () {
      if (dark === isDark()) return;
      dark = isDark();
      drawing = drawing.then(draw);
    }).observe(root, { attributes: true, attributeFilter: ["class"] });
  }

  if (document.readyState === "loading") {
    document.addEventListener("DOMContentLoaded", init, { once: true });
  } else {
    init();
  }
})();
