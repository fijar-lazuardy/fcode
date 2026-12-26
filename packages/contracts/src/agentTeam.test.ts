import * as Schema from "effect/Schema";
import { describe, expect, it } from "vite-plus/test";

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
