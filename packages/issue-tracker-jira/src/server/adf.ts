/**
 * Atlassian Document Format (ADF) <-> markdown. Jira's v3 API carries bodies as ADF JSON where
 * other trackers speak markdown. `adfToMarkdown` covers the node types a human writes; `markdownToAdf`
 * wraps markdown as a valid ADF doc without parsing inline marks. See `rewrite/03-jira-cloud-tracker.md`.
 */

export interface AdfNode {
  readonly type: string;
  /** Only the top-level `doc` carries it; Jira requires `1`. */
  readonly version?: number;
  readonly text?: string;
  readonly content?: ReadonlyArray<AdfNode>;
  readonly marks?: ReadonlyArray<{
    readonly type: string;
    readonly attrs?: Record<string, unknown>;
  }>;
  readonly attrs?: Record<string, unknown>;
}

function str(value: unknown): string | undefined {
  return typeof value === "string" && value.length > 0 ? value : undefined;
}

/** A text node with its inline marks wrapped around it, innermost first. */
function renderText(node: AdfNode): string {
  let text = node.text ?? "";
  if (text.length === 0) return "";
  for (const mark of node.marks ?? []) {
    switch (mark.type) {
      case "code":
        text = `\`${text}\``;
        break;
      case "strong":
        text = `**${text}**`;
        break;
      case "em":
        text = `*${text}*`;
        break;
      case "strike":
        text = `~~${text}~~`;
        break;
      case "link": {
        const href = str(mark.attrs?.["href"]);
        if (href !== undefined) text = `[${text}](${href})`;
        break;
      }
      default:
        break;
    }
  }
  return text;
}

/** Inline children (text, mentions, emoji, hard breaks, inline cards) joined into one line. */
function renderInline(nodes: ReadonlyArray<AdfNode> | undefined): string {
  let out = "";
  for (const node of nodes ?? []) {
    switch (node.type) {
      case "text":
        out += renderText(node);
        break;
      case "hardBreak":
        out += "\n";
        break;
      case "mention":
        out += `@${str(node.attrs?.["text"])?.replace(/^@/, "") ?? "unknown"}`;
        break;
      case "emoji":
        out += str(node.attrs?.["text"]) ?? str(node.attrs?.["shortName"]) ?? "";
        break;
      case "inlineCard":
        out += str(node.attrs?.["url"]) ?? "";
        break;
      default:
        out += renderInline(node.content);
        break;
    }
  }
  return out;
}

function renderList(node: AdfNode, ordered: boolean): string {
  const lines: string[] = [];
  let index = 1;
  for (const item of node.content ?? []) {
    if (item.type !== "listItem") continue;
    const marker = ordered ? `${index}. ` : "- ";
    const body = renderBlocks(item.content).split("\n");
    const indent = " ".repeat(marker.length);
    lines.push(
      body
        .map((line, i) => (i === 0 ? marker + line : line.length > 0 ? indent + line : line))
        .join("\n"),
    );
    index += 1;
  }
  return lines.join("\n");
}

function renderBlock(node: AdfNode): string {
  switch (node.type) {
    case "paragraph":
      return renderInline(node.content);
    case "heading": {
      const level = Math.min(6, Math.max(1, Number(node.attrs?.["level"]) || 1));
      return `${"#".repeat(level)} ${renderInline(node.content)}`;
    }
    case "bulletList":
      return renderList(node, false);
    case "orderedList":
      return renderList(node, true);
    case "codeBlock": {
      const lang = str(node.attrs?.["language"]) ?? "";
      const code = (node.content ?? []).map((child) => child.text ?? "").join("");
      return `\`\`\`${lang}\n${code}\n\`\`\``;
    }
    case "blockquote":
      return renderBlocks(node.content)
        .split("\n")
        .map((line) => `> ${line}`.trimEnd())
        .join("\n");
    case "rule":
      return "---";
    case "mediaSingle":
    case "mediaGroup":
      return renderBlocks(node.content);
    default:
      return renderInline(node.content);
  }
}

/** Block-level children separated by blank lines, empty blocks dropped. */
function renderBlocks(nodes: ReadonlyArray<AdfNode> | undefined): string {
  return (nodes ?? [])
    .map(renderBlock)
    .filter((block) => block.length > 0)
    .join("\n\n");
}

/** An ADF document (or any node) to markdown. Unknown input yields an empty string. */
export function adfToMarkdown(doc: unknown): string {
  if (doc === null || typeof doc !== "object") return "";
  const node = doc as AdfNode;
  const content = node.type === "doc" ? node.content : (node.content ?? [node]);
  return renderBlocks(content).trim();
}

/**
 * Markdown as an ADF document. Blank-line-separated blocks become paragraphs; a lone blank
 * paragraph is dropped. Inline markdown is left as literal text for now (Jira renders it readably,
 * and a round-trip through `adfToMarkdown` keeps it). An empty string yields an empty document,
 * which Jira accepts for a description.
 */
export function markdownToAdf(markdown: string): AdfNode {
  const blocks = markdown.replace(/\r\n/g, "\n").split(/\n{2,}/);
  const content: AdfNode[] = [];
  for (const block of blocks) {
    const trimmed = block.replace(/\s+$/u, "");
    if (trimmed.length === 0) continue;
    const inline: AdfNode[] = [];
    trimmed.split("\n").forEach((line, index) => {
      if (index > 0) inline.push({ type: "hardBreak" });
      if (line.length > 0) inline.push({ type: "text", text: line });
    });
    content.push({ type: "paragraph", content: inline });
  }
  return { type: "doc", version: 1, content };
}
