import {
  isListedThreadLineage,
  OrchestrationV2AppThreadLineage,
  ProjectId,
  ThreadId,
  type UsageProviderKind,
} from "@t3tools/contracts";
import type { UsageRecord } from "@t3tools/provider-core/server/usage";
import * as NodeSqliteClient from "@t3tools/shared/nodeSqliteClient";
import * as Context from "effect/Context";
import * as Effect from "effect/Effect";
import * as Layer from "effect/Layer";
import * as Option from "effect/Option";
import * as Schema from "effect/Schema";
import * as SqlClient from "effect/sql/SqlClient";

import { BUILT_IN_USAGE_DRIVERS } from "../provider/builtInDrivers.ts";
import type { UsageThreadOwner } from "./usageAggregation.ts";

export class UsageThreadOwnersReadError extends Schema.TaggedError<UsageThreadOwnersReadError>()(
  "UsageThreadOwnersReadError",
  { cause: Schema.Defect() },
) {
  override get message(): string {
    return "Could not read which threads ran the recorded sessions.";
  }
}

export class UsageThreadOwners extends Context.Service<
  UsageThreadOwners,
  {
    /** A snapshot of which thread each native session's usage counts toward. */
    readonly load: Effect.Effect<
      (record: UsageRecord) => UsageThreadOwner | undefined,
      UsageThreadOwnersReadError
    >;
  }
>()("t3/usage/UsageThreadOwners") {}

const decodeLineage = Schema.decodeUnknownOption(
  Schema.fromJsonString(OrchestrationV2AppThreadLineage),
);

// AgentSessionImporter's thread ids. Their sessions have usage from before Lokal.
const IMPORTED_THREAD_PREFIX = "import:";

const sessionKey = (provider: UsageProviderKind, sessionId: string) => `${provider}\0${sessionId}`;

/** Pi's native id is its session file, `<timestamp>_<session id>.jsonl`. */
function usageSessionId(provider: UsageProviderKind, nativeId: string): string {
  if (provider !== "pi" || !nativeId.endsWith(".jsonl")) return nativeId;
  const name = nativeId.slice(
    Math.max(nativeId.lastIndexOf("/"), nativeId.lastIndexOf("\\")) + 1,
    -".jsonl".length,
  );
  return name.slice(name.indexOf("_") + 1);
}

interface Thread {
  readonly projectId: ProjectId;
  readonly createdAt: string;
  readonly deleted: boolean;
  readonly lineage: OrchestrationV2AppThreadLineage | undefined;
}

/** The nearest listed thread at or above `threadId`, or itself when none leads there. */
function listedAncestor(threads: ReadonlyMap<string, Thread>, threadId: string): string {
  const visited = new Set<string>();
  let current = threadId;
  while (!visited.has(current)) {
    visited.add(current);
    const lineage = threads.get(current)?.lineage;
    if (lineage === undefined || isListedThreadLineage(lineage)) return current;
    const parent = lineage.parentThreadId;
    if (parent === null || !threads.has(parent)) break;
    current = parent;
  }
  return threadId;
}

const make = Effect.gen(function* () {
  const sql = yield* SqlClient.SqlClient;

  const load = Effect.gen(function* () {
    const usageProviders = new Map<string, UsageProviderKind>(
      BUILT_IN_USAGE_DRIVERS.flatMap((driver) =>
        driver.usage === undefined ? [] : [[driver.driverKind, driver.usage.provider] as const],
      ),
    );
    // A rollback replaces a provider thread's session, so older ids survive only on attempts.
    const claims = yield* sql<{
      readonly driver: string | null;
      readonly native_id: string | null;
      readonly thread_id: string | null;
      readonly used_at: string | null;
    }>`
      SELECT provider.driver,
        json_extract(provider.payload_json, '$.nativeThreadRef.nativeId') AS native_id,
        COALESCE(provider.thread_id, subagent.child_thread_id, subagent.thread_id) AS thread_id,
        NULL AS used_at
      FROM orchestration_v2_projection_provider_threads AS provider
      LEFT JOIN orchestration_v2_projection_subagents AS subagent
        ON provider.thread_id IS NULL
        AND subagent.provider_thread_id = provider.provider_thread_id
      UNION ALL
      SELECT provider.driver,
        COALESCE(
          json_extract(attempt.payload_json, '$.nativeThreadId'),
          json_extract(provider.payload_json, '$.nativeThreadRef.nativeId')
        ),
        attempt.thread_id,
        run.requested_at
      FROM orchestration_v2_projection_run_attempts AS attempt
      JOIN orchestration_v2_projection_provider_threads AS provider
        ON provider.provider_thread_id = attempt.provider_thread_id
      LEFT JOIN orchestration_v2_projection_runs AS run ON run.run_id = attempt.run_id
    `;
    const rows = yield* sql<{
      readonly thread_id: string;
      readonly project_id: string;
      readonly created_at: string;
      readonly deleted_at: string | null;
      readonly lineage_json: string | null;
    }>`
      SELECT thread_id, project_id, created_at, deleted_at,
        json_extract(payload_json, '$.lineage') AS lineage_json
      FROM orchestration_v2_projection_threads
    `;

    const threads = new Map<string, Thread>(
      rows.map((row) => [
        row.thread_id,
        {
          projectId: ProjectId.make(row.project_id),
          createdAt: row.created_at,
          deleted: row.deleted_at !== null,
          lineage: Option.getOrUndefined(decodeLineage(row.lineage_json)),
        },
      ]),
    );

    // When each imported thread first ran each session.
    const firstRuns = new Map<string, number>();
    const keyed = claims.flatMap((claim) => {
      const provider = usageProviders.get(claim.driver ?? "");
      if (provider === undefined || !claim.native_id || claim.thread_id === null) return [];
      const sessionId = usageSessionId(provider, claim.native_id);
      if (sessionId.length === 0) return [];
      const key = sessionKey(provider, sessionId);
      if (claim.used_at !== null && claim.thread_id.startsWith(IMPORTED_THREAD_PREFIX)) {
        const runKey = `${key}\0${claim.thread_id}`;
        firstRuns.set(
          runKey,
          Math.min(firstRuns.get(runKey) ?? Infinity, Date.parse(claim.used_at)),
        );
      }
      return [{ key, threadId: claim.thread_id }];
    });

    const sessions = new Map<
      string,
      { readonly owner: UsageThreadOwner; readonly claimant: string; readonly sinceMs: number }
    >();
    for (const { key, threadId } of keyed) {
      const claimant = threads.get(threadId);
      if (claimant === undefined) continue;
      const sinceMs = threadId.startsWith(IMPORTED_THREAD_PREFIX)
        ? firstRuns.get(`${key}\0${threadId}`)
        : 0;
      if (sinceMs === undefined) continue;
      const held = sessions.get(key);
      if (
        held !== undefined &&
        (held.owner.claimedAt < claimant.createdAt ||
          (held.owner.claimedAt === claimant.createdAt && held.claimant <= threadId))
      ) {
        continue;
      }
      const ownerId = listedAncestor(threads, threadId);
      const listed = threads.get(ownerId)!;
      sessions.set(key, {
        claimant: threadId,
        sinceMs,
        owner: {
          threadId: ThreadId.make(ownerId),
          projectId: listed.projectId,
          deleted: listed.deleted,
          claimedAt: claimant.createdAt,
        },
      });
    }

    return (record: UsageRecord) => {
      const session = sessions.get(sessionKey(record.provider, record.sessionId));
      return session !== undefined && record.timestampMs >= session.sinceMs
        ? session.owner
        : undefined;
    };
  }).pipe(
    NodeSqliteClient.readOnly,
    Effect.mapError((cause) => new UsageThreadOwnersReadError({ cause })),
    Effect.withSpan("UsageThreadOwners.load"),
  );

  return UsageThreadOwners.of({ load });
});

export const layer = Layer.effect(UsageThreadOwners, make);
