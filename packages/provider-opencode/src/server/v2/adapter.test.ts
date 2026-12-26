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
