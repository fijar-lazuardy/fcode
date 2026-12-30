import { assert, it } from "@effect/vitest";

import { sessionRules } from "./adapter.ts";

type Rules = Parameters<typeof sessionRules>[1];

/** OpenCode applies the last rule that matches. */
const effectOf = (rules: Rules, action: string, resource = "/repo/file.ts") =>
  rules.findLast(
    (rule) =>
      (rule.action === "*" || rule.action === action) &&
      (rule.resource === "*" || rule.resource === resource),
  )?.effect;

it("denies everything but reads to a read-only thread, whatever was granted or its agent allows", () => {
  const rules = sessionRules(
    {
      runtimeMode: "approval-required",
      interactionMode: "plan",
      sandboxPolicy: { type: "readOnly" },
    },
    [
      { action: "read", resource: "/repo/.env", effect: "ask" },
      { action: "edit", resource: "/repo/plan.md", effect: "allow" },
    ],
    [{ action: "shell", resource: "*", effect: "allow" }],
    "t3-code-thread",
  );

  assert.deepEqual(
    ["read", "glob", "grep"].map((action) => effectOf(rules, action)),
    ["allow", "allow", "allow"],
  );
  assert.deepEqual(
    ["shell", "edit", "webfetch", "subagent", "external_directory", "some_plugin_tool"].map(
      (action) => effectOf(rules, action),
    ),
    ["deny", "deny", "deny", "deny", "deny", "deny"],
  );
  assert.equal(effectOf(rules, "read", "/repo/.env"), "deny");
  assert.equal(effectOf(rules, "edit", "/repo/plan.md"), "deny");
});

it("keeps a tool of the user's MCP server allowed once granted, only while the thread has it", () => {
  const grants: Rules = [
    { action: "t3u-1-docs_search", resource: "*", effect: "allow" },
    { action: "t3u-1-docs_wiki_search", resource: "*", effect: "allow" },
    { action: "t3u-1-gone_search", resource: "*", effect: "allow" },
  ];
  const rules = sessionRules(
    { runtimeMode: "approval-required", interactionMode: "default" },
    [],
    grants,
    "t3-code-thread",
    { mcpServers: ["t3u-1-docs"], staleMcpServers: ["t3u-1-docs_wiki"], disabledSkills: [] },
  );

  assert.deepEqual(
    [
      "t3u-1-docs_search",
      "t3u-1-docs_read",
      "t3u-1-docs_wiki_search",
      "t3u-1-gone_search",
      "t3-code-thread_x",
    ].map((action) => matchedEffect(rules, action)),
    ["allow", "ask", "deny", "deny", "allow"],
  );
});

/** Like effectOf, for rules whose action ends in "*". */
const matchedEffect = (rules: Rules, action: string) =>
  rules.findLast(
    (rule) =>
      rule.resource === "*" &&
      (rule.action.endsWith("*")
        ? action.startsWith(rule.action.slice(0, -1))
        : rule.action === action),
  )?.effect;
