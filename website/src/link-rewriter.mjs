import * as NodeFS from "node:fs";
import * as NodePath from "node:path";
import * as NodeURL from "node:url";

const REPO_ROOT = NodePath.resolve(NodeURL.fileURLToPath(new URL("../..", import.meta.url)));
const DOCS_USER_DIR = NodePath.join(REPO_ROOT, "docs", "user");
const GITHUB_BLOB_BASE = "https://github.com/fijar-lazuardy/lokal/blob/main/";

const SCHEME_RE = /^[a-z][a-z0-9+.-]*:/i;

function splitHref(rawUrl) {
  const hashIdx = rawUrl.indexOf("#");
  const withoutHash = hashIdx === -1 ? rawUrl : rawUrl.slice(0, hashIdx);
  const hash = hashIdx === -1 ? "" : rawUrl.slice(hashIdx);
  const queryIdx = withoutHash.indexOf("?");
  const pathname = queryIdx === -1 ? withoutHash : withoutHash.slice(0, queryIdx);
  return { pathname, hash };
}

export function createDocsLinkRewriter() {
  const missingGuideWarnings = [];
  const missingRepoWarnings = [];

  function rewriteUrl(rawUrl, sourceFile) {
    const trimmed = rawUrl.trim();
    if (!trimmed || trimmed.startsWith("#") || trimmed.startsWith("/") || SCHEME_RE.test(trimmed)) {
      return null;
    }
    const { pathname, hash } = splitHref(trimmed);
    if (!pathname) return null;

    const targetAbs = NodePath.resolve(DOCS_USER_DIR, pathname);
    const relToDocsUser = NodePath.relative(DOCS_USER_DIR, targetAbs).split(NodePath.sep).join("/");
    const insideDocsUser =
      relToDocsUser && !relToDocsUser.startsWith("..") && !NodePath.isAbsolute(relToDocsUser);

    if (insideDocsUser && relToDocsUser.endsWith(".md") && !relToDocsUser.includes("/")) {
      const slug = relToDocsUser.slice(0, -3);
      if (!NodeFS.existsSync(targetAbs)) {
        missingGuideWarnings.push(
          `${sourceFile} -> ${trimmed} (missing docs/user/${relToDocsUser})`,
        );
      }
      return `/docs/${slug}/${hash}`;
    }

    const relToRepo = NodePath.relative(REPO_ROOT, targetAbs).split(NodePath.sep).join("/");
    if (!relToRepo.startsWith("..") && !NodePath.isAbsolute(relToRepo)) {
      if (!NodeFS.existsSync(targetAbs)) {
        missingRepoWarnings.push(`${sourceFile} -> ${trimmed} (missing ${relToRepo})`);
      }
      return `${GITHUB_BLOB_BASE}${relToRepo}${hash}`;
    }

    return null;
  }

  function satteriLinkPlugin({ fileURL }) {
    if (!fileURL) return;
    const filePath = NodePath.resolve(NodeURL.fileURLToPath(fileURL));
    if (!filePath.startsWith(DOCS_USER_DIR + NodePath.sep)) return;
    const sourceFile = NodePath.relative(DOCS_USER_DIR, filePath);

    const handleNode = (node) => {
      if (typeof node.url !== "string") return;
      const rewritten = rewriteUrl(node.url, sourceFile);
      if (rewritten && rewritten !== node.url) {
        return { ...node, url: rewritten };
      }
    };

    return {
      name: "lokal-rewrite-docs-links",
      link: handleNode,
      definition: handleNode,
    };
  }

  function integration() {
    return {
      name: "lokal-docs-link-warnings",
      hooks: {
        "astro:config:setup": ({ config }) => {
          const processor = config.markdown?.processor;
          if (processor?.options?.mdastPlugins) {
            processor.options.mdastPlugins.push(satteriLinkPlugin);
          } else {
            throw new Error(
              "Expected Astro's default Sätteri markdown processor to register docs link rewriting.",
            );
          }
        },
        "astro:build:done": ({ logger }) => {
          const uniqueGuides = [...new Set(missingGuideWarnings)].sort();
          const uniqueRepo = [...new Set(missingRepoWarnings)].sort();
          if (uniqueGuides.length > 0) {
            logger.warn(
              `Links to missing user guides (${uniqueGuides.length}):\n  - ${uniqueGuides.join("\n  - ")}`,
            );
          }
          if (uniqueRepo.length > 0) {
            logger.warn(
              `Links to missing repo files (${uniqueRepo.length}):\n  - ${uniqueRepo.join("\n  - ")}`,
            );
          }
        },
      },
    };
  }

  return { integration };
}
