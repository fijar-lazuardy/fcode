import { newAgentTeam } from "@t3tools/client-runtime/state/agent-teams";
import {
  AgentTeamId,
  DEFAULT_SERVER_SETTINGS,
  ProjectId,
  ProviderInstanceId,
  ThreadId,
  type ServerConfig,
} from "@t3tools/contracts";
import { describe, expect, it } from "vite-plus/test";

import {
  agentTeamPicker,
  anyServerSupportsTeams,
  newTaskAgentTeam,
  queuedAgentTeamId,
} from "./agentTeams";

const teamId = AgentTeamId.make("mixed");
const projectId = ProjectId.make("project");
const team = newAgentTeam({ instanceId: ProviderInstanceId.make("claude"), model: "sonnet" });
const config = (capable: boolean, teams = { [teamId]: team }) =>
  ({
    environment: { capabilities: capable ? { agentTeams: true } : {} },
    settings: { ...DEFAULT_SERVER_SETTINGS, agentTeams: teams, defaultAgentTeamId: teamId },
  }) as unknown as ServerConfig;
const thread = (lineage: {
  readonly relationshipToParent?: "subagent" | "fork";
  readonly sideChat?: boolean;
  readonly workflowStep?: boolean;
}) => ({
  lineage: {
    rootThreadId: ThreadId.make("root"),
    parentThreadId: lineage.relationshipToParent ? ThreadId.make("root") : null,
    relationshipToParent: null,
    ...lineage,
  },
});

describe("agent team picker", () => {
  const picker = (input: Partial<Parameters<typeof agentTeamPicker>[0]>) =>
    agentTeamPicker({
      config: config(true),
      thread: thread({}),
      teamId,
      operateDenied: false,
      ...input,
    });

  it("offers the server's teams and marks the one in use", () => {
    expect(picker({})).toMatchObject({ selected: { id: teamId }, disabled: false });
    expect(picker({ thread: null, teamId: null })?.selected).toBeNull();
  });

  it("is hidden without the capability, without teams and for a thread doing a task", () => {
    expect(picker({ config: config(false) })).toBeNull();
    expect(picker({ config: null })).toBeNull();
    expect(picker({ config: config(true, {}) })).toBeNull();
    expect(picker({ thread: thread({ relationshipToParent: "subagent" }) })).toBeNull();
    expect(picker({ thread: thread({ relationshipToParent: "fork", sideChat: true }) })).toBeNull();
    expect(picker({ thread: thread({ workflowStep: true }) })).toBeNull();
  });

  it("is disabled without the operate permission", () => {
    expect(picker({ operateDenied: true })?.disabled).toBe(true);
  });
});

describe("new task team", () => {
  it("follows the project until picked, and keeps an explicit none", () => {
    expect(newTaskAgentTeam(config(true), projectId, undefined)?.id).toBe(teamId);
    expect(newTaskAgentTeam(config(true), projectId, null)).toBeNull();
    expect(newTaskAgentTeam(config(false), projectId, teamId)).toBeNull();
  });

  it("sends a queued team only to a server with teams, and none for a deleted one", () => {
    expect(queuedAgentTeamId(config(true), teamId)).toBe(teamId);
    expect(queuedAgentTeamId(config(true), null)).toBeNull();
    expect(queuedAgentTeamId(config(true), AgentTeamId.make("gone"))).toBeNull();
    expect(queuedAgentTeamId(config(true), undefined)).toBeUndefined();
    expect(queuedAgentTeamId(config(false), teamId)).toBeUndefined();
  });
});

describe("anyServerSupportsTeams", () => {
  const config = (agentTeams: boolean) =>
    ({ environment: { capabilities: { agentTeams } } }) as never;

  it("offers Teams once any paired server has them", () => {
    expect(anyServerSupportsTeams(new Map())).toBe(false);
    expect(anyServerSupportsTeams(new Map([["a", config(false)]]))).toBe(false);
    expect(
      anyServerSupportsTeams(
        new Map([
          ["a", config(false)],
          ["b", config(true)],
        ]),
      ),
    ).toBe(true);
  });
});
