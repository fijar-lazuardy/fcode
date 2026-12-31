import * as NodeCrypto from "node:crypto";
import * as NodeFS from "node:fs";
import * as NodePath from "node:path";
import * as NodeURL from "node:url";

const SCRIPT_RE = /<script\b([^>]*)>([\s\S]*?)<\/script>/gi;
const SRC_ATTR_RE = /(?:^|\s)src\s*=/i;
const TYPE_ATTR_RE = /(?:^|\s)type\s*=\s*(?:"([^"]*)"|'([^']*)'|([^\s>]+))/i;
const EXECUTABLE_TYPES = new Set(["", "text/javascript", "application/javascript", "module"]);

function collectHtmlFiles(dir) {
  const files = [];
  if (!NodeFS.existsSync(dir)) return files;
  for (const entry of NodeFS.readdirSync(dir, { withFileTypes: true })) {
    const full = NodePath.join(dir, entry.name);
    if (entry.isDirectory()) files.push(...collectHtmlFiles(full));
    else if (entry.name.endsWith(".html")) files.push(full);
  }
  return files;
}

function collectInlineScriptHashes(docsDir) {
  const hashes = new Set();
  for (const file of collectHtmlFiles(docsDir)) {
    const html = NodeFS.readFileSync(file, "utf8");
    for (const match of html.matchAll(SCRIPT_RE)) {
      const attrs = match[1] ?? "";
      const body = match[2] ?? "";
      if (SRC_ATTR_RE.test(attrs)) continue;
      const typeMatch = attrs.match(TYPE_ATTR_RE);
      const type = (typeMatch?.[1] ?? typeMatch?.[2] ?? typeMatch?.[3] ?? "").trim().toLowerCase();
      if (!EXECUTABLE_TYPES.has(type)) continue;
      const normalized = body.replace(/\r\n/g, "\n");
      const hash = NodeCrypto.createHash("sha256").update(normalized, "utf8").digest("base64");
      hashes.add(`'sha256-${hash}'`);
    }
  }
  return [...hashes].sort();
}

export function lokalHeadersIntegration() {
  return {
    name: "lokal-docs-headers",
    hooks: {
      "astro:build:done": ({ dir, logger }) => {
        const distDir = NodeURL.fileURLToPath(dir);
        const publicHeadersPath = NodePath.resolve(distDir, "../public/_headers");
        const baseHeaders = NodeFS.readFileSync(publicHeadersPath, "utf8").trimEnd();
        const docsDir = NodePath.join(distDir, "docs");
        const scriptHashes = collectInlineScriptHashes(docsDir);
        const scriptSrc = ["'self'", ...scriptHashes, "'wasm-unsafe-eval'"].join(" ");
        // Starlight uses inline styles for Expressive Code/UI and data: SVG masks for search icons.
        // Pagefind fetches index files and runs WASM in a same-origin context.
        const docsCsp = [
          "default-src 'none'",
          `script-src ${scriptSrc}`,
          "style-src 'self' 'unsafe-inline'",
          "img-src 'self' data:",
          "font-src 'self'",
          "connect-src 'self'",
          "manifest-src 'self'",
          "worker-src 'self'",
          "base-uri 'none'",
          "form-action 'none'",
          "frame-ancestors 'none'",
        ].join("; ");

        const headerLine = `  Content-Security-Policy: ${docsCsp}`;
        if (headerLine.length > 2000) {
          throw new Error(
            `Generated /docs/* CSP header exceeds Cloudflare's 2000-character limit (${headerLine.length}).`,
          );
        }

        const output = [
          baseHeaders,
          "",
          "/_astro/*",
          "  ! Cache-Control",
          "  Cache-Control: public, max-age=31536000, immutable",
          "",
          "/pagefind/*",
          "  ! Content-Security-Policy",
          "  Content-Security-Policy: default-src 'none'; script-src 'self' 'wasm-unsafe-eval'; connect-src 'self'; worker-src 'self'",
          "",
          "/docs/*",
          "  ! Content-Security-Policy",
          headerLine,
          "",
        ].join("\n");

        NodeFS.writeFileSync(NodePath.join(distDir, "_headers"), output, "utf8");
        logger.info(
          `Wrote dist/_headers with ${scriptHashes.length} inline script hash(es) for /docs/* (${headerLine.length} chars).`,
        );
      },
    },
  };
}
