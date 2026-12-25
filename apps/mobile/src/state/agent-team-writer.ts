import { useAtomValue } from "@effect/atom-react";
import { errorDisplayMessage } from "@t3tools/client-runtime/errors";
import { runAtomCommand, squashAtomCommandFailure } from "@t3tools/client-runtime/state/runtime";
import {
  AuthSettingsWriteScope,
  type EnvironmentId,
  type ServerSettings,
} from "@t3tools/contracts";
import * as Equal from "effect/Equal";
import { Atom } from "effect/reactivity";
import { msg } from "gt-react-native";

import type { TeamChange } from "../features/settings/agentTeamSettings";
import { m } from "../i18n/messages";
import { appAtomRegistry } from "./atom-registry";
import { environmentPresentations } from "./presentation";
import { environmentServerConfigsAtom, serverEnvironment } from "./server";
import { readEnvironmentScope } from "./session";

/** The settings to build on while the config stream has not shown all our saves; else null. */
const unshownAtom = Atom.family((environmentId: EnvironmentId) =>
  Atom.make<ServerSettings | null>(null).pipe(
    Atom.keepAlive,
    Atom.withLabel(`mobile:agent-teams:unshown:${environmentId}`),
  ),
);
const pendingAtom = Atom.family((environmentId: EnvironmentId) =>
  Atom.make(0).pipe(Atom.keepAlive, Atom.withLabel(`mobile:agent-teams:pending:${environmentId}`)),
);

const configSettings = (environmentId: EnvironmentId) =>
  appAtomRegistry.get(environmentServerConfigsAtom).get(environmentId)?.settings;

interface Tracked {
  /** What the config stream showed last. */
  streamed: ServerSettings;
  /** The server's answers to our saves that the stream has not brought yet, oldest first. */
  unshown: ServerSettings[];
  newest: ServerSettings;
  /** What the stream showed since the save on its way was sent. */
  during: ServerSettings[];
}

const tracked = new Map<EnvironmentId, Tracked>();

const isRecord = (value: unknown): value is Record<string, unknown> =>
  typeof value === "object" && value !== null && Object.getPrototypeOf(value) === Object.prototype;

/** `ours` with whatever `theirs` changed since `base`. */
function rebase(base: unknown, theirs: unknown, ours: unknown): unknown {
  if (Equal.equals(base, theirs)) return ours;
  if (!isRecord(base) || !isRecord(theirs) || !isRecord(ours)) return theirs;
  return Object.fromEntries(
    Object.keys({ ...ours, ...theirs })
      .map((key) => [key, rebase(base[key], theirs[key], ours[key])] as const)
      .filter(([, value]) => value !== undefined),
  );
}

function publish(environmentId: EnvironmentId, state: Tracked) {
  appAtomRegistry.set(unshownAtom(environmentId), state.unshown.length > 0 ? state.newest : null);
}

/** Follows one server's stream from its first save on, so no step of it is missed. */
function track(environmentId: EnvironmentId, streamed: ServerSettings): Tracked {
  const existing = tracked.get(environmentId);
  if (existing) return existing;
  const state: Tracked = { streamed, unshown: [], newest: streamed, during: [] };
  tracked.set(environmentId, state);
  appAtomRegistry.subscribe(environmentServerConfigsAtom, () => {
    const next = configSettings(environmentId);
    if (!next || Equal.equals(next, state.streamed)) return;
    const echoed = state.unshown.findIndex((answer) => Equal.equals(answer, next));
    if (echoed >= 0) {
      state.unshown = state.unshown.slice(echoed + 1);
      state.newest = state.unshown.at(-1) ?? next;
    } else {
      state.newest =
        state.unshown.length > 0
          ? (rebase(state.streamed, next, state.newest) as ServerSettings)
          : next;
      // The stream may skip an echo; once it shows all our saves, none is left to wait for.
      if (Equal.equals(state.newest, next)) state.unshown = [];
    }
    state.streamed = next;
    state.during.push(next);
    publish(environmentId, state);
  });
  appAtomRegistry.subscribe(environmentPresentations.presentationsAtom, () => {
    if (isConnected(environmentId)) return;
    // A new connection starts from the server's own state, and no missed echo will follow.
    state.unshown = [];
    state.newest = state.streamed;
    publish(environmentId, state);
  });
  return state;
}

const isConnected = (environmentId: EnvironmentId) =>
  appAtomRegistry.get(environmentPresentations.presentationsAtom).get(environmentId)?.connection
    .phase === "connected";

/** A server's settings as last saved from here or streamed, and whether a save is on its way. */
export function useTeamSettings(environmentId: EnvironmentId, streamed: ServerSettings) {
  const unshown = useAtomValue(unshownAtom(environmentId));
  const pending = useAtomValue(pendingAtom(environmentId)) > 0;
  return { settings: unshown ?? streamed, pending };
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
    if (!streamed || !isConnected(environmentId)) {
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
    const state = track(environmentId, streamed);
    const sentFrom = state.newest;
    const patch = change(sentFrom);
    if (patch === null) return { status: "gone" };
    state.during = [];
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
    const answer = result.value;
    const shown =
      state.during.some((settings) => Equal.equals(settings, answer)) ||
      (state.unshown.length === 0 && Equal.equals(state.streamed, answer));
    if (!shown) {
      // What the stream brought meanwhile may be newer than this answer.
      state.newest = rebase(sentFrom, state.newest, answer) as ServerSettings;
      if (Equal.equals(state.newest, state.streamed)) state.unshown = [];
      else state.unshown.push(answer);
      publish(environmentId, state);
    }
    return { status: "saved" };
  };
  count(1);
  const write = (queues.get(environmentId) ?? Promise.resolve()).then(run);
  const settled = write.catch(() => {}).then(() => count(-1));
  queues.set(environmentId, settled);
  return write;
}
