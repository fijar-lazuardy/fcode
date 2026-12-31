// The TeX to SVG converter that mathjax.sh bundles.
const { mathjax } = require("mathjax-full/js/mathjax.js");
const { TeX } = require("mathjax-full/js/input/tex.js");
const { SVG } = require("mathjax-full/js/output/svg.js");
const { liteAdaptor } = require("mathjax-full/js/adaptors/liteAdaptor.js");
const { RegisterHTMLHandler } = require("mathjax-full/js/handlers/html.js");
require("mathjax-full/js/input/tex/base/BaseConfiguration.js");
require("mathjax-full/js/input/tex/ams/AmsConfiguration.js");
require("mathjax-full/js/input/tex/color/ColorConfiguration.js");
require("mathjax-full/js/input/tex/boldsymbol/BoldsymbolConfiguration.js");
require("mathjax-full/js/input/tex/braket/BraketConfiguration.js");
require("mathjax-full/js/input/tex/cancel/CancelConfiguration.js");
require("mathjax-full/js/input/tex/textmacros/TextMacrosConfiguration.js");

const adaptor = liteAdaptor();
RegisterHTMLHandler(adaptor);
const fail = (_, err) => {
  throw err;
};
const tex = new TeX({
  // Without require, href and html: a formula loads and links nothing.
  packages: ["base", "ams", "color", "boldsymbol", "braket", "cancel", "textmacros"],
  formatError: fail,
});
const doc = mathjax.document("", {
  InputJax: tex,
  OutputJax: new SVG({ fontCache: "none" }),
  compileError: (_doc, _math, err) => {
    throw err;
  },
  typesetError: (_doc, _math, err) => {
    throw err;
  },
});

export function render(source, display) {
  tex.reset();
  return adaptor.innerHTML(doc.convert(source, { display }));
}
