import { assert, describe, it } from "@effect/vitest";
import { NodeId } from "@t3tools/contracts";
import * as Effect from "effect/Effect";
import * as Result from "effect/Result";

import { agentTeamReviewOutputSchema, agentTeamReviewVerdict } from "./agentTeamReview.ts";
import { checkOutput, outputRequestProblem } from "./runOutput.ts";

const answer = (...statuses: ReadonlyArray<string>) => ({
  checks: Object.fromEntries(
    statuses.map((status, index) => [String(index + 1), { status, reason: "Because." }]),
  ),
  findings: [],
});

const task = { id: NodeId.make("node:review"), role: "review", briefRevisionId: "revision" };
const run = (
  ordinal: number,
  status: "completed" | "cancelled" | "failed" | "interrupted" | "rolled_back",
  ...statuses: ReadonlyArray<string>
) => ({
  ordinal,
  status,
  outputSchema: agentTeamReviewOutputSchema(["First", "Second"]),
  ...(statuses.length === 0
    ? {}
    : { output: { value: answer(...statuses), submittedAt: "2026-01-01T00:00:00.000Z" } }),
});

describe("agentTeamReview", () => {
  it.each(["failed", "interrupted", "rolled_back"] as const)(
    "does not count what a %s turn submitted",
    (status) => {
      const verdict = agentTeamReviewVerdict(task, [
        run(1, status, "pass", "pass"),
        run(2, "completed"),
      ]);
      assert.equal(verdict?.outcome, "missing");
    },
  );

  it("counts only the task's own turns", () => {
    const other = { ...run(2, "completed", "fail", "fail"), delegatedTaskId: NodeId.make("other") };
    const verdict = agentTeamReviewVerdict(task, [run(1, "completed", "pass", "pass"), other]);
    assert.equal(verdict?.outcome, "pass");
  });

  it.each(["x", '"', "\\", "\n", "\u0001", "\ud800"])(
    "keeps the schema for the largest legal brief usable when it repeats %j",
    (character) => {
      const schema = agentTeamReviewOutputSchema(
        Array.from({ length: 20 }, () => character.repeat(500)),
      );
      assert.isNull(outputRequestProblem(schema, { text: "Review it." }));
    },
  );

  it.effect("asks for every check with a reason and nothing else", () =>
    Effect.gen(function* () {
      const schema = agentTeamReviewOutputSchema(["Tests pass", "Docs updated"]);
      const submit = (value: unknown) =>
        checkOutput(schema, JSON.stringify(value)).pipe(Effect.map(Result.isSuccess));
      const complete = answer("pass", "not_verified");

      assert.isFalse(yield* submit(answer("pass")));
      assert.isFalse(yield* submit({ ...complete, outcome: "pass" }));
      assert.isFalse(yield* submit(answer("pass", "pass", "pass")));
      assert.isFalse(yield* submit(answer("pass", "skipped")));
      assert.isFalse(
        yield* submit({
          ...complete,
          checks: { ...complete.checks, "2": { status: "pass", reason: "" } },
        }),
      );
      // A rejected answer can be corrected and sent again.
      assert.isTrue(yield* submit(complete));
    }),
  );

  it.each([
    { statuses: ["pass", "pass"], outcome: "pass" },
    { statuses: ["pass", "not_verified"], outcome: "not_verified" },
    { statuses: ["not_verified", "fail"], outcome: "fail" },
  ])("derives $outcome from $statuses", ({ statuses, outcome }) => {
    const verdict = agentTeamReviewVerdict(task, [run(1, "completed", ...statuses)]);
    assert.equal(verdict?.outcome, outcome);
    assert.deepEqual(
      verdict?.checks.map((check) => check.check),
      ["First", "Second"],
    );
  });
});
