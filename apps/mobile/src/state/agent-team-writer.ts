import { useAtomValue } from "@effect/atom-react";
import { errorDisplayMessage } from "@t3tools/client-runtime/errors";
import { runAtomCommand, squashAtomCommandFailure } from "@t3tools/client-runtime/state/runtime";
import {
  AuthSettingsWriteScope,
  type EnvironmentId,
  type ServerSettings,
} from "@t3tools/contracts";
import { Atom } from "effect/reactivity";
import { msg } from "gt-react-native";

import type { TeamChange } from "../features/settings/agentTeamSettings";
import { m } from "../i18n/messages";
import { appAtomRegistry } from "./atom-registry";
import { environmentPresentations } from "./presentation";
import { environmentServerConfigsAtom, serverEnvironment } from "./server";
import { readEnvironmentScope } from "./session";

/** The server's answer to a save, held until its config stream brings the change. */
const savedAtom = Atom.family((environmentId: EnvironmentId) =>
  Atom.make<{ readonly over: ServerSettings; readonly saved: ServerSettings } | null>(null).pipe(
    Atom.keepAlive,
    Atom.withLabel(`mobile:agent-teams:saved:${environmentId}`),
  ),
);
const pendingAtom = Atom.family((environmentId: EnvironmentId) =>
  Atom.make(0).pipe(Atom.keepAlive, Atom.withLabel(`mobile:agent-teams:pending:${environmentId}`)),
);

const configSettings = (environmentId: EnvironmentId) =>
  appAtomRegistry.get(environmentServerConfigsAtom).get(environmentId)?.settings;

function latest(
  settings: ServerSettings,
  held: { readonly over: ServerSettings; readonly saved: ServerSettings } | null,
): ServerSettings {
  return held?.over === settings ? held.saved : settings;
}

/** A server's settings as last saved from here or streamed, and whether a save is on its way. */
export function useTeamSettings(environmentId: EnvironmentId, streamed: ServerSettings) {
  const held = useAtomValue(savedAtom(environmentId));
  const pending = useAtomValue(pendingAtom(environmentId)) > 0;
  return { settings: latest(streamed, held), pending };
}

export type TeamWrite =
  | { readonly status: "saved" }
  /** There was nothing to change: the team is gone. */
  | { readonly status: "gone" }
  | { readonly status: "refused"; readonly error: string };

const queues = new Map<EnvironmentId, Promise<unknown>>();

/**
 * Saves a change to one server's teams. A team is replaced whole, so saves run one at a time and
 * each is made from the newest settings; a change made elsewhere to another field survives.
 */
export function writeTeamSettings(
  environmentId: EnvironmentId,
  change: TeamChange,
): Promise<TeamWrite> {
  const count = (by: number) =>
    appAtomRegistry.set(
      pendingAtom(environmentId),
      appAtomRegistry.get(pendingAtom(environmentId)) + by,
    );
  const run = async (): Promise<TeamWrite> => {
    const streamed = configSettings(environmentId);
    const connected =
      appAtomRegistry.get(environmentPresentations.presentationsAtom).get(environmentId)?.connection
        .phase === "connected";
    if (!streamed || !connected) {
      return {
        status: "refused",
        error: m(msg("This server is offline. Reconnect to change its teams.")),
      };
    }
    if (!readEnvironmentScope(environmentId, AuthSettingsWriteScope)) {
      return {
        status: "refused",
        error: m(msg("This session can view this server's teams but can't change them.")),
      };
    }
    const patch = change(latest(streamed, appAtomRegistry.get(savedAtom(environmentId))));
    if (patch === null) return { status: "gone" };
    const result = await runAtomCommand(
      appAtomRegistry,
      serverEnvironment.updateSettings,
      { environmentId, input: { patch } },
      { label: "change agent teams", reportFailure: false },
    );
    if (result._tag === "Failure") {
      return {
        status: "refused",
        error: errorDisplayMessage(squashAtomCommandFailure(result), m) ?? m(msg("Try again.")),
      };
    }
    if (configSettings(environmentId) === streamed) {
      appAtomRegistry.set(savedAtom(environmentId), { over: streamed, saved: result.value });
    }
    return { status: "saved" };
  };
  count(1);
  const write = (queues.get(environmentId) ?? Promise.resolve()).then(run);
  const settled = write.catch(() => {}).then(() => count(-1));
  queues.set(environmentId, settled);
  return write;
}
