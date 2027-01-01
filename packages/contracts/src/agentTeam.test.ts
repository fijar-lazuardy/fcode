import * as Schema from "effect/Schema";
import { describe, expect, it } from "vite-plus/test";

import { AgentTeamId } from "./agentTeam.ts";
import { ServerSettings, ServerSettingsPatch } from "./settings.ts";

const lead = { instanceId: "claudeAgent", model: "opus" };
const team = {
  name: "Mixed",
  lead,
  flow: "auto",
  steps: ["research"],
  planApproval: true,
  maxParallel: 4,
  maxReviewRounds: 2,
  addedLater: { keep: 1 },
  roles: {
    research: { modelSelection: lead, instructions: "Look", addedLater: "member" },
    addedRole: { modelSelection: lead },
  },
};

const decodeSettings = Schema.decodeUnknownSync(ServerSettings);
const encodeSettings = Schema.encodeSync(ServerSettings);
const decodePatch = Schema.decodeUnknownSync(ServerSettingsPatch);
const encodePatch = Schema.encodeSync(ServerSettingsPatch);

describe("agent teams from a newer server", () => {
  it("keeps unknown fields of the team, its roles and members through a round trip", () => {
    const settings = decodeSettings({ agentTeams: { t: team } });
    expect(encodeSettings(settings).agentTeams).toEqual({ t: team });
    expect(encodePatch(decodePatch({ agentTeams: { t: team } })).agentTeams).toEqual({ t: team });
  });

  it("still fills the defaults and checks what it knows", () => {
    expect(
      decodePatch({ agentTeams: { t: { name: " A ", lead, roles: {} } } }).agentTeams,
    ).toMatchObject({ t: { name: "A", flow: "auto", planApproval: true, maxParallel: 4 } });
    expect(() => decodePatch({ agentTeams: { t: { name: "A", lead } } })).toThrow();
    expect(() => decodePatch({ agentTeams: { t: { ...team, maxParallel: 0 } } })).toThrow();
  });
});

describe("role backup models", () => {
  const model = (name: string) => ({ instanceId: "codex", model: name });
  const roleOf = (fallbacks: ReadonlyArray<unknown>) => ({
    agentTeams: {
      t: { name: "T", lead, roles: { review: { modelSelection: model("first"), fallbacks } } },
    },
  });
  const backups = (fallbacks: ReadonlyArray<unknown>) =>
    decodeSettings(roleOf(fallbacks)).agentTeams[AgentTeamId.make("t")]?.roles.review?.fallbacks;

  it("drops an unreadable or repeated entry alone and keeps at most 8", () => {
    expect(
      backups([{ model: "" }, model("first"), model("a"), "junk", model("a"), model("b")]),
    ).toEqual([model("a"), model("b")]);
    expect(backups(Array.from({ length: 10 }, (_, index) => model(`m${index}`)))).toHaveLength(8);
  });

  it("round-trips a list, an empty list and a member without the key", () => {
    for (const fallbacks of [[model("a")], []]) {
      const patch = decodePatch(roleOf(fallbacks));
      expect(encodePatch(patch).agentTeams).toMatchObject(roleOf(fallbacks).agentTeams);
    }
    const plain = decodeSettings({ agentTeams: { t: team } });
    expect(encodeSettings(plain).agentTeams).toEqual({ t: team });
  });
});
