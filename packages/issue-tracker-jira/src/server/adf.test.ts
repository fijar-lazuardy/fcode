import { describe, expect, it } from "@effect/vitest";

import { adfToMarkdown, markdownToAdf } from "./adf.ts";

describe("adfToMarkdown", () => {
  it("renders paragraphs, headings, marks and links", () => {
    const doc = {
      type: "doc",
      version: 1,
      content: [
        { type: "heading", attrs: { level: 2 }, content: [{ type: "text", text: "Title" }] },
        {
          type: "paragraph",
          content: [
            { type: "text", text: "plain " },
            { type: "text", text: "bold", marks: [{ type: "strong" }] },
            { type: "text", text: " and " },
            { type: "text", text: "code", marks: [{ type: "code" }] },
            { type: "text", text: " and " },
            {
              type: "text",
              text: "a link",
              marks: [{ type: "link", attrs: { href: "https://x.test" } }],
            },
          ],
        },
      ],
    };
    expect(adfToMarkdown(doc)).toBe(
      "## Title\n\nplain **bold** and `code` and [a link](https://x.test)",
    );
  });

  it("renders lists, code blocks and blockquotes", () => {
    const doc = {
      type: "doc",
      content: [
        {
          type: "bulletList",
          content: [
            {
              type: "listItem",
              content: [{ type: "paragraph", content: [{ type: "text", text: "one" }] }],
            },
            {
              type: "listItem",
              content: [{ type: "paragraph", content: [{ type: "text", text: "two" }] }],
            },
          ],
        },
        {
          type: "codeBlock",
          attrs: { language: "ts" },
          content: [{ type: "text", text: "const x = 1" }],
        },
        {
          type: "blockquote",
          content: [{ type: "paragraph", content: [{ type: "text", text: "quoted" }] }],
        },
      ],
    };
    expect(adfToMarkdown(doc)).toBe("- one\n- two\n\n```ts\nconst x = 1\n```\n\n> quoted");
  });

  it("renders mentions, emoji and hard breaks, and ignores unknown input", () => {
    const doc = {
      type: "doc",
      content: [
        {
          type: "paragraph",
          content: [
            { type: "mention", attrs: { text: "@Theo" } },
            { type: "text", text: " ping" },
            { type: "hardBreak" },
            { type: "text", text: "next line" },
          ],
        },
      ],
    };
    expect(adfToMarkdown(doc)).toBe("@Theo ping\nnext line");
    expect(adfToMarkdown(null)).toBe("");
    expect(adfToMarkdown(undefined)).toBe("");
    expect(adfToMarkdown("not adf")).toBe("");
  });
});

describe("markdownToAdf", () => {
  it("wraps blocks as paragraphs with hard breaks, dropping blank blocks", () => {
    expect(markdownToAdf("first line\nsecond line\n\n\nthird block")).toEqual({
      type: "doc",
      version: 1,
      content: [
        {
          type: "paragraph",
          content: [
            { type: "text", text: "first line" },
            { type: "hardBreak" },
            { type: "text", text: "second line" },
          ],
        },
        { type: "paragraph", content: [{ type: "text", text: "third block" }] },
      ],
    });
  });

  it("produces an empty document for an empty body", () => {
    expect(markdownToAdf("")).toEqual({ type: "doc", version: 1, content: [] });
  });

  it("round-trips plain prose back to the same markdown", () => {
    const markdown = "A first paragraph.\n\nA second one with a word.";
    expect(adfToMarkdown(markdownToAdf(markdown))).toBe(markdown);
  });
});
