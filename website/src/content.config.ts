import * as NodeFS from "node:fs";
import * as NodePath from "node:path";
import * as NodeURL from "node:url";
import { defineCollection } from "astro:content";
import { docsSchema } from "@astrojs/starlight/schema";
import { getSidebarGuideSlugs } from "./sidebar.mjs";

const WEBSITE_DIR = NodePath.resolve(NodeURL.fileURLToPath(new URL("..", import.meta.url)));
const DOCS_USER_DIR = NodePath.resolve(WEBSITE_DIR, "../docs/user");
const DOCS_INDEX_PATH = NodePath.resolve(WEBSITE_DIR, "src/docs-index.md");
const GITHUB_EDIT_BASE = "https://github.com/fijar-lazuardy/lokal/edit/main/docs/user/";

function stripInlineMarkdown(text) {
  return text
    .replace(/!\[([^\]]*)\]\([^)]*\)/g, "$1")
    .replace(/\[([^\]]+)\]\([^)]*\)/g, "$1")
    .replace(/`([^`]+)`/g, "$1")
    .replace(/\*\*([^*]+)\*\*/g, "$1")
    .replace(/__([^_]+)__/g, "$1")
    .replace(/\*([^*]+)\*/g, "$1")
    .replace(/_([^_]+)_/g, "$1")
    .replace(/<[^>]+>/g, "")
    .replace(/\s+/g, " ")
    .trim();
}

function extractTitleAndBody(raw, filename) {
  const normalized = raw.replace(/\r\n/g, "\n").trimStart();
  const match = normalized.match(/^#\s+(.+)\n?/);
  if (!match) {
    throw new Error(`Guide docs/user/${filename} is missing a leading '# ' heading.`);
  }
  const title = stripInlineMarkdown(match[1]);
  const body = normalized.slice(match[0].length).replace(/^\n+/, "");
  return { title, body };
}

function extractDescription(body) {
  const lines = body.split("\n");
  const paragraph = [];
  let inFence = false;

  for (const rawLine of lines) {
    const line = rawLine.trim();
    if (line.startsWith("```") || line.startsWith("~~~")) {
      if (paragraph.length > 0) break;
      inFence = !inFence;
      continue;
    }
    if (inFence) continue;
    if (!line) {
      if (paragraph.length > 0) break;
      continue;
    }
    if (
      paragraph.length === 0 &&
      (line.startsWith("#") ||
        line.startsWith("|") ||
        line.startsWith(">") ||
        line.startsWith("<") ||
        /^[-*+]\s+/.test(line) ||
        /^\d+\.\s+/.test(line))
    ) {
      continue;
    }
    if (
      paragraph.length > 0 &&
      (line.startsWith("#") ||
        line.startsWith("|") ||
        line.startsWith(">") ||
        /^[-*+]\s+/.test(line) ||
        /^\d+\.\s+/.test(line))
    ) {
      break;
    }
    paragraph.push(line);
  }

  const plain = stripInlineMarkdown(paragraph.join(" "));
  if (plain.length <= 220) return plain;
  return plain.slice(0, 217).replace(/\s+\S*$/, "") + "…";
}

function validateSidebarCoverage(guideFiles) {
  const fileSlugs = new Set(guideFiles.map((f) => f.slice(0, -3)));
  const sidebarSlugs = getSidebarGuideSlugs();

  const missingFromSidebar = [...fileSlugs].filter((s) => !sidebarSlugs.has(s)).sort();
  const missingFiles = [...sidebarSlugs].filter((s) => !fileSlugs.has(s)).sort();

  if (missingFromSidebar.length > 0 || missingFiles.length > 0) {
    const parts = [];
    if (missingFromSidebar.length > 0) {
      parts.push(
        `Guides in docs/user missing from website/src/sidebar.mjs: ${missingFromSidebar
          .map((s) => `${s}.md`)
          .join(", ")}`,
      );
    }
    if (missingFiles.length > 0) {
      parts.push(
        `Entries in website/src/sidebar.mjs without a file in docs/user: ${missingFiles
          .map((s) => `${s}.md`)
          .join(", ")}`,
      );
    }
    throw new Error(parts.join("\n"));
  }
}

const lokalUserDocsLoader = {
  name: "lokal-user-docs-loader",
  async load({ store, parseData, renderMarkdown, generateDigest, watcher, logger }) {
    const sync = async () => {
      const guideFiles = NodeFS.readdirSync(DOCS_USER_DIR)
        .filter((name) => name.endsWith(".md"))
        .sort();

      validateSidebarCoverage(guideFiles);
      store.clear();

      const indexBody = NodeFS.readFileSync(DOCS_INDEX_PATH, "utf8");
      const indexData = await parseData({
        id: "docs",
        data: {
          title: "Lokal documentation",
          description:
            "User guides for installing, pairing, configuring, and using Lokal with coding agents.",
          editUrl: false,
        },
      });
      store.set({
        id: "docs",
        data: indexData,
        body: indexBody,
        digest: generateDigest(indexBody),
        rendered: await renderMarkdown(indexBody, {
          fileURL: NodeURL.pathToFileURL(DOCS_INDEX_PATH),
        }),
      });

      for (const filename of guideFiles) {
        const slug = filename.slice(0, -3);
        const id = `docs/${slug}`;
        const absPath = NodePath.join(DOCS_USER_DIR, filename);
        const raw = NodeFS.readFileSync(absPath, "utf8");
        const { title, body } = extractTitleAndBody(raw, filename);
        const description = extractDescription(body);
        const data = await parseData({
          id,
          data: {
            title,
            description: description || undefined,
            editUrl: `${GITHUB_EDIT_BASE}${filename}`,
          },
        });
        const rendered = await renderMarkdown(body, { fileURL: NodeURL.pathToFileURL(absPath) });
        store.set({
          id,
          data,
          body,
          digest: generateDigest(raw),
          rendered,
        });
      }
    };

    await sync();
    watcher?.add([DOCS_USER_DIR, DOCS_INDEX_PATH]);
    watcher?.on("all", (_event, file) => {
      if (file !== DOCS_INDEX_PATH && !file.startsWith(DOCS_USER_DIR + NodePath.sep)) return;
      sync().catch((error) => logger.error(error.message));
    });
  },
};

export const collections = {
  docs: defineCollection({
    loader: lokalUserDocsLoader,
    schema: docsSchema(),
  }),
};
