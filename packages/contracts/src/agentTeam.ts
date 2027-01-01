import * as Effect from "effect/Effect";
import * as Option from "effect/Option";
import * as Schema from "effect/Schema";
import * as SchemaTransformation from "effect/SchemaTransformation";

import {
  IsoDateTime,
  keepUnknownOverrideKeys,
  RunId,
  RuntimeRequestId,
  TrimmedNonEmptyString,
} from "./baseSchemas.ts";
import { ModelSelection } from "./modelSelection.ts";

export const AgentTeamId = TrimmedNonEmptyString.check(Schema.isMaxLength(64)).pipe(
  Schema.brand("AgentTeamId"),
);
export type AgentTeamId = typeof AgentTeamId.Type;

/** The roles a Fixed team runs one after another, in their default order. */
const AgentTeamStep = Schema.Literals(["research", "plan", "implementation", "review"]);

/** The roles a lead hands work to. It asks the advisor when a decision is hard, at no set step. */
export const AgentTeamRole = Schema.Literals([...AgentTeamStep.literals, "advisor"]);
export type AgentTeamRole = typeof AgentTeamRole.Type;

const MAX_FALLBACKS = 8;
const decodeModel = Schema.decodeUnknownOption(ModelSelection);
const encodeModel = Schema.encodeSync(ModelSelection);

const memberFields = {
  modelSelection: ModelSelection,
  /** Added to every task this role is given. */
  instructions: Schema.optionalKey(TrimmedNonEmptyString.check(Schema.isMaxLength(4_000))),
};

/** Backup models, tried in order. An entry that cannot be read or repeats a model drops alone. */
const memberFallbacks = (
  primary: ModelSelection,
  entries: ReadonlyArray<unknown>,
): ReadonlyArray<ModelSelection> => {
  const seen = new Set([JSON.stringify([primary.instanceId, primary.model])]);
  return entries
    .flatMap((entry) => Option.toArray(decodeModel(entry)))
    .filter((selection) => {
      const key = JSON.stringify([selection.instanceId, selection.model]);
      return !seen.has(key) && Boolean(seen.add(key));
    })
    .slice(0, MAX_FALLBACKS);
};

// Teams are replaced whole, so an older client must send back what a newer server added.
const AgentTeamMember = keepUnknownOverrideKeys(
  Schema.Struct({
    ...memberFields,
    fallbacks: Schema.optionalKey(Schema.Array(Schema.Unknown)),
  }),
).pipe(
  Schema.decodeTo(
    Schema.toType(
      keepUnknownOverrideKeys(
        Schema.Struct({
          ...memberFields,
          fallbacks: Schema.optionalKey(Schema.Array(ModelSelection)),
        }),
      ),
    ),
    SchemaTransformation.transform({
      decode: ({ fallbacks, ...member }) => ({
        ...member,
        ...(fallbacks === undefined
          ? {}
          : { fallbacks: memberFallbacks(member.modelSelection, fallbacks) }),
      }),
      encode: ({ fallbacks, ...member }) => ({
        ...member,
        ...(fallbacks === undefined
          ? {}
          : { fallbacks: fallbacks.map((selection) => encodeModel(selection)) }),
      }),
    }),
  ),
);
export type AgentTeamMember = typeof AgentTeamMember.Type;

/** Auto lets the lead choose the steps; Fixed holds it to `steps`. */
export const AgentTeamFlow = Schema.Literals(["auto", "fixed"]).pipe(
  Schema.withDecodingDefault(Effect.succeed("auto" as const)),
);

export const AgentTeam = keepUnknownOverrideKeys(
  Schema.Struct({
    name: TrimmedNonEmptyString.check(Schema.isMaxLength(80)),
    lead: ModelSelection,
    /** A role left out is work the lead does itself. */
    roles: keepUnknownOverrideKeys(
      Schema.Struct({
        research: Schema.optionalKey(AgentTeamMember),
        plan: Schema.optionalKey(AgentTeamMember),
        implementation: Schema.optionalKey(AgentTeamMember),
        review: Schema.optionalKey(AgentTeamMember),
        advisor: Schema.optionalKey(AgentTeamMember),
      } satisfies Record<AgentTeamRole, unknown>),
    ),
    flow: AgentTeamFlow,
    steps: Schema.Array(AgentTeamStep)
      .check(Schema.isUnique())
      .pipe(Schema.withDecodingDefault(Effect.succeed([...AgentTeamStep.literals]))),
    planApproval: Schema.Boolean.pipe(Schema.withDecodingDefault(Effect.succeed(true))),
    maxParallel: Schema.Int.check(Schema.isBetween({ minimum: 1, maximum: 20 })).pipe(
      Schema.withDecodingDefault(Effect.succeed(4)),
    ),
    maxReviewRounds: Schema.Int.check(Schema.isBetween({ minimum: 0, maximum: 10 })).pipe(
      Schema.withDecodingDefault(Effect.succeed(2)),
    ),
  }),
);
export type AgentTeam = typeof AgentTeam.Type;

const decodeEntry = Schema.decodeUnknownOption(Schema.Tuple([AgentTeamId, AgentTeam]));
const encodeTeam = Schema.encodeSync(AgentTeam);

/** Stored teams. One this build cannot read drops alone, so it cannot reset the other settings. */
export const StoredAgentTeams = Schema.Record(Schema.String, Schema.Unknown).pipe(
  Schema.decodeTo(
    Schema.Record(AgentTeamId, Schema.toType(AgentTeam)),
    SchemaTransformation.transform<
      Readonly<Record<string, AgentTeam>>,
      Readonly<Record<string, unknown>>
    >({
      decode: (entries) =>
        Object.fromEntries(
          Object.entries(entries).flatMap((entry) => Option.toArray(decodeEntry(entry))),
        ),
      encode: (teams) =>
        Object.fromEntries(Object.entries(teams).map(([id, team]) => [id, encodeTeam(team)])),
    }),
  ),
);

/** Stored loosely so a future revision format never drops the brief on the next thread write. */
export const AgentTeamBriefDecision = Schema.Struct({
  revisionId: Schema.String,
  status: Schema.String,
  feedback: Schema.optional(Schema.String),
  decidedAt: IsoDateTime,
  teamId: Schema.String,
  /** The latest run when the user decided. Rolling it back voids the decision. */
  afterRunId: Schema.NullOr(RunId),
});
export type AgentTeamBriefDecision = typeof AgentTeamBriefDecision.Type;

export const AgentTeamBrief = Schema.Struct({
  revisionId: Schema.String,
  goal: Schema.String,
  doneWhen: Schema.Array(Schema.String),
  limits: Schema.optional(Schema.String),
  plan: Schema.optional(Schema.String),
  updatedAt: IsoDateTime,
  pendingApprovalRequestId: Schema.optional(RuntimeRequestId),
  decision: Schema.optional(AgentTeamBriefDecision),
});
export type AgentTeamBrief = typeof AgentTeamBrief.Type;

/** A step of a Fixed team the user skipped. Stored loosely, like the brief. */
export const AgentTeamStepSkip = Schema.Struct({
  step: Schema.String,
  teamId: Schema.String,
  /** The latest run when the user skipped. Rolling it back voids the skip. */
  afterRunId: Schema.NullOr(RunId),
  skippedAt: IsoDateTime,
});
export type AgentTeamStepSkip = typeof AgentTeamStepSkip.Type;

/** A reviewer's answer to each check. Stored loosely, like the brief. */
export const AgentTeamReviewVerdict = Schema.Struct({
  /** pass, fail, not_verified, or missing when the reviewer submitted none. */
  outcome: Schema.String,
  checks: Schema.Array(
    Schema.Struct({ check: Schema.String, status: Schema.String, reason: Schema.String }),
  ),
  findings: Schema.Array(Schema.String),
  briefRevisionId: Schema.String,
});
export type AgentTeamReviewVerdict = typeof AgentTeamReviewVerdict.Type;

/** Size limits apply only when writing a brief through the tool or internal command. */
export const AgentTeamBriefContent = Schema.Struct({
  goal: TrimmedNonEmptyString.check(Schema.isMaxLength(1_000)),
  doneWhen: Schema.Array(TrimmedNonEmptyString.check(Schema.isMaxLength(500))).check(
    Schema.isMinLength(1),
    Schema.isMaxLength(20),
  ),
  limits: Schema.optional(TrimmedNonEmptyString.check(Schema.isMaxLength(2_000))),
  plan: Schema.optional(TrimmedNonEmptyString.check(Schema.isMaxLength(8_000))),
});
export type AgentTeamBriefContent = typeof AgentTeamBriefContent.Type;
