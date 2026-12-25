import {
  AgentTeamId,
  NodeId,
  ProviderInstanceId,
  RunId,
  RuntimeRequestId,
  ThreadId,
} from "@t3tools/contracts";
import * as DateTime from "effect/DateTime";
import { describe, expect, it } from "vite-plus/test";

import { makeSubagentChildThread, subagentThreadTitle } from "./subagentProjection.ts";

describe("subagentThreadTitle", () => {
  it("clips a long prompt without splitting a surrogate pair", () => {
    const title = (prompt: string) =>
      subagentThreadTitle({ parentTitle: "Parent", prompt, ordinal: 1 });

    expect(title(`${"a".repeat(68)}😀 and more work.`)).toBe(`${"a".repeat(68)}...`);
    expect(title(`${"a".repeat(67)}😀 and more work.`)).toBe(`${"a".repeat(67)}😀...`);
  });
});

describe("makeSubagentChildThread", () => {
  it("does not inherit agentTeamId or teamBrief", () => {
    const now = DateTime.makeUnsafe("2026-12-25T00:00:00.000Z");
    const parentId = ThreadId.make("parent");
    const instanceId = ProviderInstanceId.make("codex");
    const modelSelection = { instanceId, model: "gpt-5" };
    const child = makeSubagentChildThread({
      parentThread: {
        createdBy: "user",
        creationSource: "web",
        id: parentId,
        projectId: "project" as never,
        title: "Parent",
        providerInstanceId: instanceId,
        modelSelection,
        runtimeMode: "full-access",
        interactionMode: "default",
        agentTeamId: AgentTeamId.make("team-1"),
        teamBrief: {
          revisionId: "rev-1",
          recordedInRunId: RunId.make("run-1"),
          goal: "Ship it",
          doneWhen: ["tests pass"],
          limits: "No schema changes",
          plan: "1. Do it",
          updatedAt: "2026-12-25T00:00:00.000Z",
          pendingApprovalRequestId: RuntimeRequestId.make("req-1"),
        },
        branch: null,
        worktreePath: null,
        activeProviderThreadId: null,
        lineage: { parentThreadId: null, relationshipToParent: null, rootThreadId: parentId },
        forkedFrom: null,
        createdAt: now,
        updatedAt: now,
        archivedAt: null,
        settledOverride: null,
        settledAt: null,
        lastVisitedAt: null,
        deletedAt: null,
      },
      childThreadId: ThreadId.make("child"),
      parentNodeId: NodeId.make("node-1"),
      activeProviderThreadId: null,
      providerInstanceId: instanceId,
      modelSelection,
      title: "Child",
      now,
      createdBy: "agent",
      creationSource: "mcp",
    });

    expect(child.agentTeamId).toBeUndefined();
    expect(child.teamBrief).toBeUndefined();
  });
});
