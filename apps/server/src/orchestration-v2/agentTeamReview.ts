import type {
  AgentTeamReviewVerdict,
  OrchestrationV2Run,
  OrchestrationV2Subagent,
} from "@t3tools/contracts";
import * as Option from "effect/Option";
import * as Schema from "effect/Schema";

// Marks a run's output schema as a team review's.
const REVIEW_SCHEMA_TITLE = "agent_team_review";

const CheckStatus = Schema.Literals(["pass", "fail", "not_verified"]);

// Each of these takes six characters as JSON, which could push the schema past its size limit.
const inSchema = (check: string): string => check.replace(/[^\P{Cc}\n\t]|\p{Cs}/gu, " ");

/** The result a team's reviewer owes: one answer per "done when" check, keyed "1" to "N". */
export function agentTeamReviewOutputSchema(
  doneWhen: ReadonlyArray<string>,
): Readonly<Record<string, Schema.Json>> {
  const keys = doneWhen.map((_, index) => String(index + 1));
  return {
    title: REVIEW_SCHEMA_TITLE,
    type: "object",
    additionalProperties: false,
    required: ["checks", "findings"],
    properties: {
      checks: {
        type: "object",
        additionalProperties: false,
        required: keys,
        properties: Object.fromEntries(
          doneWhen.map((check, index) => [
            keys[index]!,
            {
              type: "object",
              description: inSchema(check.trim()),
              additionalProperties: false,
              required: ["status", "reason"],
              properties: {
                status: { type: "string", enum: [...CheckStatus.literals] },
                reason: { type: "string", minLength: 1, maxLength: 1_000 },
              },
            },
          ]),
        ),
      },
      findings: { type: "array", maxItems: 20, items: { type: "string", maxLength: 1_000 } },
    },
  };
}

const decodeSchema = Schema.decodeUnknownOption(
  Schema.Struct({
    title: Schema.Literal(REVIEW_SCHEMA_TITLE),
    properties: Schema.Struct({
      checks: Schema.Struct({
        properties: Schema.Record(Schema.String, Schema.Struct({ description: Schema.String })),
      }),
    }),
  }),
);

export const isAgentTeamReviewRun = (run: Pick<OrchestrationV2Run, "outputSchema">): boolean =>
  Option.isSome(decodeSchema(run.outputSchema));

const decodeSubmission = Schema.decodeUnknownOption(
  Schema.Struct({
    checks: Schema.Record(
      Schema.String,
      Schema.Struct({ status: CheckStatus, reason: Schema.String }),
    ),
    findings: Schema.Array(Schema.String),
  }),
);

/**
 * The verdict of a completed review task from its child's runs, or undefined when it was not asked
 * for one. The checks are those the reviewer was given, and the latest submission counts.
 */
export function agentTeamReviewVerdict(
  task: Pick<OrchestrationV2Subagent, "id" | "role" | "briefRevisionId">,
  childRuns: ReadonlyArray<
    Pick<OrchestrationV2Run, "ordinal" | "status" | "delegatedTaskId" | "outputSchema" | "output">
  >,
): AgentTeamReviewVerdict | undefined {
  const { briefRevisionId } = task;
  if (task.role !== "review" || briefRevisionId === undefined) return undefined;
  const asked = childRuns
    .filter(
      (run) =>
        (run.delegatedTaskId ?? task.id) === task.id &&
        run.status !== "rolled_back" &&
        run.status !== "failed" &&
        run.status !== "interrupted",
    )
    .toSorted((left, right) => right.ordinal - left.ordinal)
    .flatMap((run) => {
      const schema = Option.getOrUndefined(decodeSchema(run.outputSchema));
      return schema === undefined ? [] : [{ schema, output: run.output }];
    });
  if (asked.length === 0) return undefined;
  const answered = asked.find((run) => run.output !== undefined);
  const submission = Option.getOrUndefined(decodeSubmission(answered?.output?.value));
  if (answered === undefined || submission === undefined) {
    return { outcome: "missing", checks: [], findings: [], briefRevisionId };
  }
  const checks = Object.entries(answered.schema.properties.checks.properties).map(
    ([key, { description }]) => ({
      check: description,
      status: submission.checks[key]?.status ?? "not_verified",
      reason: submission.checks[key]?.reason ?? "",
    }),
  );
  const outcome = checks.some((check) => check.status === "fail")
    ? "fail"
    : checks.some((check) => check.status === "not_verified")
      ? "not_verified"
      : "pass";
  return { outcome, checks, findings: submission.findings, briefRevisionId };
}

export const AGENT_TEAM_REVIEW_UNFINISHED =
  "No review verdict: the review did not finish, so the work has neither passed nor failed. You may review it again.";

const clip = (text: string, length: number): string =>
  text.length > length ? `${text.slice(0, length)}…` : text;

const MAX_FINDINGS_SHOWN = 10;

/** The verdict as told to the lead, clipped so it always fits ahead of the reviewer's own text. */
export function formatAgentTeamReviewVerdict(verdict: AgentTeamReviewVerdict): string {
  if (verdict.outcome === "missing") {
    return "Review verdict: MISSING. The review ended without a valid verdict, so the work has neither passed nor failed. You may review it again.";
  }
  const open = verdict.checks.flatMap((check, index) =>
    check.status === "pass"
      ? []
      : [
          `${index + 1}. ${check.status.toUpperCase()}: ${clip(check.check, 200)}\n   Reason: ${clip(check.reason, 400)}`,
        ],
  );
  const lines = [
    `Review verdict: ${verdict.outcome.toUpperCase()} (${verdict.checks.length - open.length} of ${verdict.checks.length} checks passed)`,
    ...open,
  ];
  if (verdict.findings.length > 0) {
    lines.push(
      "Findings:",
      ...verdict.findings.slice(0, MAX_FINDINGS_SHOWN).map((finding) => `- ${clip(finding, 300)}`),
    );
    const hidden = verdict.findings.length - MAX_FINDINGS_SHOWN;
    if (hidden > 0) lines.push(`(${hidden} more findings in task_status)`);
  }
  return lines.join("\n");
}
