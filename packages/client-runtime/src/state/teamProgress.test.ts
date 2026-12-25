import {
  AgentTeamId,
  DEFAULT_SERVER_SETTINGS,
  EnvironmentId,
  ORCHESTRATION_V2_WS_METHODS,
  type OrchestrationV2TeamProgress,
  type ServerConfig,
} from "@t3tools/contracts";
import { describe, expect, it } from "@effect/vitest";
import * as Deferred from "effect/Deferred";
import * as Effect from "effect/Effect";
import * as Layer from "effect/Layer";
import * as Option from "effect/Option";
import * as Queue from "effect/Queue";
import * as Stream from "effect/Stream";
import * as SubscriptionRef from "effect/SubscriptionRef";
import { AsyncResult, Atom, AtomRegistry } from "effect/reactivity";

import {
  AVAILABLE_CONNECTION_STATE,
  PrimaryConnectionTarget,
  type PreparedConnection,
  type SupervisorConnectionState,
} from "../connection/model.ts";
import * as EnvironmentRegistry from "../connection/registry.ts";
import * as EnvironmentSupervisor from "../connection/supervisor.ts";
import type { WsRpcProtocolClient } from "../rpc/protocol.ts";
import type * as RpcSession from "../rpc/session.ts";
import type { EnvironmentThreadStructure } from "./models.ts";
import { createEnvironmentThreadDetailAtoms } from "./threadDetail.ts";
import { EMPTY_ENVIRONMENT_THREAD_STATE, type EnvironmentThreadState } from "./threadState.ts";
import { createTeamProgressAtoms } from "./orchestration.ts";
import { v2Projection, v2ThreadId } from "./orchestrationV2TestFixtures.ts";
import { EMPTY_SHELL_STATE } from "./shell.ts";

const TARGET = new PrimaryConnectionTarget({
  environmentId: EnvironmentId.make("environment"),
  label: "Test environment",
  httpBaseUrl: "https://environment.example.test",
  wsBaseUrl: "wss://environment.example.test",
});
const CONNECTED: SupervisorConnectionState = {
  ...AVAILABLE_CONNECTION_STATE,
  desired: true,
  phase: "connected",
};
const teamId = AgentTeamId.make("m");

const serverConfig = (agentTeams: boolean) =>
  ({
    environment: { capabilities: { repositoryIdentity: true, agentTeams } },
    settings: DEFAULT_SERVER_SETTINGS,
  }) as ServerConfig;

const thread = (runs: number, text = ""): EnvironmentThreadStructure => ({
  environmentId: TARGET.environmentId,
  projection: {
    ...v2Projection,
    thread: { ...v2Projection.thread, agentTeamId: teamId },
    runs: Array.from({ length: runs }, (_, index) => ({ id: `r${index}`, status: "completed" })),
    messages: text === "" ? [] : [{ id: "m1", text }],
  } as never,
});

const progress = (used: number): OrchestrationV2TeamProgress => ({
  steps: [],
  rounds: { used, limit: 2, waiting: false },
});

const harness = Effect.fn("TestTeamProgress.harness")(function* (agentTeams: boolean) {
  const requests = yield* Queue.unbounded<Deferred.Deferred<OrchestrationV2TeamProgress>>();
  const session = () =>
    ({
      client: {
        [ORCHESTRATION_V2_WS_METHODS.getTeamProgress]: () =>
          Effect.gen(function* () {
            const answer = yield* Deferred.make<OrchestrationV2TeamProgress>();
            yield* Queue.offer(requests, answer);
            return yield* Deferred.await(answer);
          }),
      } as unknown as WsRpcProtocolClient,
    }) as RpcSession.RpcSession;
  const state = yield* SubscriptionRef.make(CONNECTED);
  const current = yield* SubscriptionRef.make(Option.some(session()));
  const supervisor = EnvironmentSupervisor.EnvironmentSupervisor.of({
    target: TARGET,
    state,
    session: current,
    prepared: yield* SubscriptionRef.make<Option.Option<PreparedConnection>>(Option.none()),
    connect: Effect.void,
    disconnect: Effect.void,
    retryNow: Effect.void,
  } satisfies EnvironmentSupervisor.EnvironmentSupervisor["Service"]);
  const provide = Effect.provideService(EnvironmentSupervisor.EnvironmentSupervisor, supervisor);
  const runtime = Atom.runtime(
    Layer.succeed(EnvironmentRegistry.EnvironmentRegistry, {
      run: (_id: EnvironmentId, effect: Effect.Effect<unknown>) => provide(effect),
      followStream: (_id: EnvironmentId, stream: Stream.Stream<unknown>) =>
        Stream.provideService(stream, EnvironmentSupervisor.EnvironmentSupervisor, supervisor),
    } as unknown as EnvironmentRegistry.EnvironmentRegistry["Service"]),
  );
  const threadAtom = Atom.make<EnvironmentThreadStructure | null>(thread(1));
  const atoms = createTeamProgressAtoms(runtime, {
    thread: () => threadAtom,
    serverConfig: () => Atom.make<ServerConfig | null>(serverConfig(agentTeams)),
    shellState: () => Atom.make(EMPTY_SHELL_STATE),
  });
  const view = atoms(TARGET.environmentId, v2ThreadId);
  const registry = AtomRegistry.make();
  yield* Effect.addFinalizer(() => Effect.sync(() => registry.dispose()));
  const used = () => Option.getOrNull(AsyncResult.value(registry.get(view)))?.rounds?.used ?? null;
  /** Lets the request in flight finish with `answer` and reach the view. */
  const settle = (request: Deferred.Deferred<OrchestrationV2TeamProgress>, rounds: number) =>
    Deferred.succeed(request, progress(rounds)).pipe(
      Effect.andThen(AtomRegistry.getResult(registry, view, { suspendOnWaiting: true })),
      Effect.tap(() => Effect.yieldNow),
    );
  const reconnect = SubscriptionRef.set(current, Option.some(session()));
  return { registry, view, runtime, threadAtom, requests, used, settle, reconnect };
});

describe("team progress query", () => {
  it.effect("asks one request at a time and keeps the last answer meanwhile", () =>
    Effect.gen(function* () {
      const { registry, view, threadAtom, requests, used, settle, reconnect } =
        yield* harness(true);
      registry.mount(view);
      const first = yield* Queue.take(requests);

      // Changes while it is out wait for it, and are asked about once.
      registry.set(threadAtom, thread(2));
      registry.set(threadAtom, thread(3));
      yield* Effect.yieldNow;
      expect(yield* Queue.size(requests)).toBe(0);
      // The next one starts as this one lands.
      yield* Deferred.succeed(first, progress(0));
      const second = yield* Queue.take(requests);
      expect(used()).toBe(0);
      yield* settle(second, 1);
      expect(used()).toBe(1);
      expect(yield* Queue.size(requests)).toBe(0);

      // Streamed text asks nothing.
      registry.set(threadAtom, thread(3, "Hel"));
      yield* Effect.yieldNow;
      yield* settle(yield* Queue.take(requests), 1);
      registry.set(threadAtom, thread(3, "Hello there"));
      yield* Effect.yieldNow;
      expect(yield* Queue.size(requests)).toBe(0);

      yield* reconnect;
      const afterReconnect = yield* Queue.take(requests);
      expect(used()).toBe(1);
      yield* settle(afterReconnect, 2);
      expect(used()).toBe(2);
    }),
  );

  it.effect("sends nothing for a long streamed answer, nor once the thread is left", () =>
    Effect.gen(function* () {
      const { registry, runtime, requests } = yield* harness(true);
      const answer = (text: string, runs: number) =>
        AsyncResult.success<EnvironmentThreadState>({
          ...EMPTY_ENVIRONMENT_THREAD_STATE,
          data: Option.some({
            ...thread(runs).projection,
            messages: [{ id: "m1", role: "assistant", text, streaming: true }],
            turnItems: [{ id: "i1", type: "assistant_message", status: "running", text }],
            visibleTurnItems: [],
          } as never),
          status: "live",
        });
      const stateAtom = Atom.make(answer("a", 1));
      // The thread as the app reads it, streamed text and all.
      const { quietThreadAtom } = createEnvironmentThreadDetailAtoms(() => stateAtom);
      const view = createTeamProgressAtoms(runtime, {
        thread: (environmentId, threadId) => quietThreadAtom({ environmentId, threadId }),
        serverConfig: () => Atom.make<ServerConfig | null>(serverConfig(true)),
        shellState: () => Atom.make(EMPTY_SHELL_STATE),
      })(TARGET.environmentId, v2ThreadId);

      const leave = registry.mount(view);
      yield* Deferred.succeed(yield* Queue.take(requests), progress(0));
      yield* AtomRegistry.getResult(registry, view, { suspendOnWaiting: true });
      yield* Effect.yieldNow;
      for (let length = 2; length < 200; length += 1) {
        registry.set(stateAtom, answer("a".repeat(length), 1));
      }
      yield* Effect.yieldNow;
      expect(yield* Queue.size(requests)).toBe(0);

      leave();
      yield* Effect.yieldNow;
      registry.set(stateAtom, answer("done", 2));
      yield* Effect.yieldNow;
      expect(yield* Queue.size(requests)).toBe(0);
    }),
  );

  it.effect("sends nothing to a server without teams", () =>
    Effect.gen(function* () {
      const { registry, view, requests } = yield* harness(false);
      registry.mount(view);
      yield* Effect.yieldNow;
      expect(Option.getOrNull(AsyncResult.value(registry.get(view)))).toBeNull();
      expect(yield* Queue.size(requests)).toBe(0);
    }),
  );
});
