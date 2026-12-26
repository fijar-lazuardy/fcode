// @effect-diagnostics nodeBuiltinImport:off - generates keys and opens sealed text.
import * as NodeCrypto from "node:crypto";

import * as NodeCryptoLayer from "@effect/platform-node/NodeCrypto";
import * as NodeServices from "@effect/platform-node/NodeServices";
import { assert, it } from "@effect/vitest";
import {
  AuthSessionId,
  CommandId,
  EnvironmentId,
  EventId,
  MessageId,
  type OrchestrationV2DomainEvent,
  type OrchestrationV2Run,
  type OrchestrationV2RuntimeRequest,
  type OrchestrationV2TurnItem,
  PHONE_NOTIFICATION_ANSWER_PATH,
  PhoneNotificationSealed,
  ProjectId,
  ProviderDriverKind,
  ProviderInstanceId,
  ProviderSessionId,
  RuntimeRequestId,
  ThreadId,
  TurnItemId,
} from "@t3tools/contracts";
import * as DateTime from "effect/DateTime";
import * as Effect from "effect/Effect";
import * as Layer from "effect/Layer";
import * as Logger from "effect/Logger";
import * as References from "effect/References";
import * as Schema from "effect/Schema";
import * as Stream from "effect/Stream";
import * as SqlClient from "effect/sql/SqlClient";
import * as TestClock from "effect/testing/TestClock";
import * as Tracer from "effect/Tracer";
import { HttpRouter, HttpServerRequest, HttpServerResponse } from "effect/http";
import type * as ProviderAdapter from "@t3tools/provider-core/server/ProviderAdapter";

import * as ServerSecretStore from "../auth/ServerSecretStore.ts";
import * as SessionStore from "../auth/SessionStore.ts";
import * as ServerConfig from "../config.ts";
import * as ServerEnvironment from "../environment/ServerEnvironment.ts";
import { CodexProviderCapabilitiesV2 } from "../orchestration-v2/Adapters/CodexAdapterV2.ts";
import * as EventSink from "../orchestration-v2/EventSink.ts";
import * as Orchestrator from "../orchestration-v2/Orchestrator.ts";
import * as ProjectionStore from "../orchestration-v2/ProjectionStore.ts";
import * as ProjectStore from "../orchestration-v2/ProjectStore.ts";
import * as ProviderAdapterRegistry from "../orchestration-v2/ProviderAdapterRegistry.ts";
import * as ProviderReplayHarness from "../orchestration-v2/testkit/ProviderReplayHarness.ts";
import * as ThreadManagementService from "../orchestration-v2/ThreadManagementService.ts";
import * as SqlitePersistence from "../persistence/Sqlite.ts";
import * as ServerRuntimeStartup from "../serverRuntimeStartup.ts";
import { approvalFacts } from "./alertContent.ts";
import * as FcmClient from "./FcmClient.ts";
import * as PhoneNotificationHttp from "./http.ts";
import * as PhoneApprovalAnswers from "./PhoneApprovalAnswers.ts";
import * as PhoneNotificationReactor from "./PhoneNotificationReactor.ts";
import * as PhoneNotifications from "./PhoneNotifications.ts";
import { SERVICE_ACCOUNT_SECRET } from "./serviceAccount.ts";

const { privateKey } = NodeCrypto.generateKeyPairSync("rsa", {
  modulusLength: 2048,
  publicKeyEncoding: { type: "spki", format: "pem" },
  privateKeyEncoding: { type: "pkcs8", format: "pem" },
});
const phoneKey = NodeCrypto.randomBytes(32);
const phone = AuthSessionId.make("session-phone");
const instanceId = ProviderInstanceId.make("codex");
const modelSelection = { instanceId, model: "gpt-5.1-codex" };
const adapter = {
  instanceId,
  driver: ProviderDriverKind.make("codex"),
  getCapabilities: () => Effect.succeed(CodexProviderCapabilitiesV2),
  planSelectionTransition: () => Effect.succeed({ type: "apply_on_next_turn" as const }),
  openSession: () => Effect.die("No provider process needed for notifications"),
} as ProviderAdapter.ProviderAdapterV2["Service"];

type Sent = Parameters<FcmClient.FcmClient["Service"]["send"]>[0];

interface World {
  readonly sent: Array<Sent>;
  /** The phone's pairing; undefined once revoked. */
  scopes: ReadonlyArray<string> | undefined;
  /** How the next dispatch goes wrong. */
  dispatch?: "fails" | "refused" | "reply lost" | "unreadable" | undefined;
}

const makeWorld = (): World => ({
  sent: [],
  scopes: ["orchestration:read", "orchestration:operate"],
});

function layerTest(world: World) {
  const layerDatabase = SqlitePersistence.layerMemory;
  const layerThreads = Layer.effect(
    ThreadManagementService.ThreadManagementService,
    Effect.gen(function* () {
      const orchestrator = yield* Orchestrator.OrchestratorV2;
      const sql = yield* SqlClient.SqlClient;
      return ThreadManagementService.ThreadManagementService.of({
        dispatch: (command) =>
          Effect.suspend(() => {
            const fault = world.dispatch;
            world.dispatch = undefined;
            if (fault === "fails") return Effect.die("unavailable");
            // A refusal the orchestrator records under the command's id.
            if (fault === "refused") {
              return orchestrator.dispatch({
                ...command,
                requestId: RuntimeRequestId.make("request:gone"),
              } as typeof command);
            }
            if (fault === "unreadable") {
              return orchestrator
                .dispatch(command)
                .pipe(
                  Effect.andThen(
                    sql`ALTER TABLE orchestration_v2_projection_runtime_requests RENAME TO gone`,
                  ),
                  Effect.andThen(Effect.die("lost")),
                );
            }
            return orchestrator
              .dispatch(command)
              .pipe(Effect.tap(() => (fault === "reply lost" ? Effect.die("lost") : Effect.void)));
          }),
      } as ThreadManagementService.ThreadManagementService["Service"]);
    }),
  );
  return Layer.mergeAll(PhoneNotificationReactor.layer, PhoneApprovalAnswers.layer).pipe(
    Layer.provideMerge(PhoneNotifications.layer),
    Layer.provideMerge(layerThreads),
    Layer.provideMerge(
      Layer.mergeAll(
        layerDatabase,
        ProjectionStore.layer.pipe(Layer.provide(layerDatabase)),
        ProjectStore.layer.pipe(Layer.provide(layerDatabase)),
        ProviderReplayHarness.layerWithRegistry(
          { name: "phone-answers" },
          ProviderAdapterRegistry.layerFromAdapters([adapter]),
          { databaseLayer: layerDatabase, runEffectWorker: false },
        ),
        Layer.mock(SessionStore.SessionStore)({
          cookieName: "t3_session",
          legacyCookieName: undefined,
          streamChanges: Stream.empty,
          listActive: () =>
            Effect.map(
              DateTime.now,
              (now) =>
                (world.scopes === undefined
                  ? []
                  : [
                      {
                        sessionId: phone,
                        expiresAt: DateTime.add(now, { hours: 24 }),
                        scopes: world.scopes,
                      },
                    ]) as never,
            ),
        }),
        Layer.mock(ServerEnvironment.ServerEnvironment)({
          getEnvironmentId: Effect.succeed(EnvironmentId.make("environment:one")),
        }),
        Layer.mock(ServerRuntimeStartup.ServerRuntimeStartup)({
          enqueueCommand: (effect) => effect,
        }),
        Layer.mock(FcmClient.FcmClient)({
          send: (message) => Effect.sync(() => void world.sent.push(message)),
        }),
        ServerSecretStore.layer.pipe(
          Layer.provide(ServerConfig.layerTest(process.cwd(), { prefix: "t3-answers-" })),
        ),
      ),
    ),
    Layer.provide(Layer.merge(NodeServices.layer, NodeCryptoLayer.layer)),
  );
}

let sequence = 0;
const nextId = (prefix: string) => `${prefix}:${++sequence}`;

const happen = Effect.fn(function* (event: Record<string, unknown>) {
  const sink = yield* EventSink.EventSinkV2;
  const reactor = yield* PhoneNotificationReactor.PhoneNotificationReactor;
  const complete = {
    id: EventId.make(nextId("event")),
    occurredAt: yield* DateTime.now,
    ...event,
  } as OrchestrationV2DomainEvent;
  yield* sink.write({ events: [complete] });
  yield* reactor.handle(complete);
});

const settle = Effect.gen(function* () {
  const reactor = yield* PhoneNotificationReactor.PhoneNotificationReactor;
  yield* TestClock.adjust("2 seconds");
  yield* reactor.drain;
});

/** A registered phone and a running turn in a thread of a named project. */
const start = Effect.fn(function* () {
  const secrets = yield* ServerSecretStore.ServerSecretStore;
  yield* secrets.set(
    SERVICE_ACCOUNT_SECRET,
    new TextEncoder().encode(
      JSON.stringify({
        type: "service_account",
        project_id: "test-project",
        client_email: "sender@test-project.iam.gserviceaccount.com",
        private_key: privateKey,
      }),
    ),
  );
  const notifications = yield* PhoneNotifications.PhoneNotifications;
  yield* notifications.register(phone, {
    token: "phone",
    kinds: { needsYou: true, finished: true, failed: true },
    key: phoneKey.toString("base64"),
  });
  const projectId = ProjectId.make(nextId("project"));
  const projects = yield* ProjectStore.ProjectStoreV2;
  const now = DateTime.formatIso(yield* DateTime.now);
  yield* projects.apply({
    type: "project.created",
    payload: {
      projectId,
      title: "Rocket",
      workspaceRoot: "/repo/rocket",
      defaultModelSelection: null,
      scripts: [],
      createdAt: now,
      updatedAt: now,
    },
  } as never);
  const orchestrator = yield* Orchestrator.OrchestratorV2;
  const projections = yield* ProjectionStore.ProjectionStoreV2;
  const threadId = ThreadId.make(nextId("thread"));
  yield* orchestrator.dispatch({
    type: "thread.create",
    commandId: CommandId.make(nextId("command")),
    threadId,
    projectId,
    title: "Fix the launch",
    modelSelection,
    runtimeMode: "full-access",
    interactionMode: "default",
    branch: null,
    worktreePath: null,
    createdBy: "user",
    creationSource: "web",
  });
  yield* orchestrator.dispatch({
    type: "message.dispatch",
    commandId: CommandId.make(nextId("command")),
    threadId,
    messageId: MessageId.make(nextId("message")),
    text: "Do the thing",
    attachments: [],
    dispatchMode: { type: "start_immediately" },
    createdBy: "user",
    creationSource: "web",
  });
  return (yield* projections.getThreadRecords(threadId, ["runs"])).runs[0]!;
});

/** The provider asks: a request and the card that shows it. */
const ask = Effect.fn(function* (
  run: OrchestrationV2Run,
  item: Record<string, unknown> = { prompt: "git push origin main" },
  overrides: Partial<OrchestrationV2RuntimeRequest> = {},
) {
  const now = yield* DateTime.now;
  const requestId = RuntimeRequestId.make(nextId("request:mcp-elicitation:private-server"));
  const request = {
    id: requestId,
    nodeId: run.rootNodeId!,
    providerTurnId: null,
    nativeRequestRef: null,
    kind: "command" as const,
    status: "pending" as const,
    responseCapability: {
      type: "live" as const,
      providerSessionId: ProviderSessionId.make("provider-session:one"),
    },
    createdAt: now,
    resolvedAt: null,
    ...overrides,
  };
  const turnItem = {
    id: TurnItemId.make(nextId("item")),
    threadId: run.threadId,
    runId: run.id,
    nodeId: run.rootNodeId!,
    providerThreadId: null,
    providerTurnId: null,
    nativeItemRef: null,
    parentItemId: null,
    ordinal: ++sequence,
    status: "waiting",
    title: null,
    startedAt: now,
    completedAt: null,
    updatedAt: now,
    type: "approval_request",
    requestId,
    requestKind: "command",
    ...item,
  } as OrchestrationV2TurnItem;
  yield* happen({
    type: "provider-session.attached",
    threadId: run.threadId,
    driver: adapter.driver,
    providerInstanceId: instanceId,
    payload: {
      id: ProviderSessionId.make("provider-session:one"),
      driver: adapter.driver,
      providerInstanceId: instanceId,
      status: "ready",
      cwd: "/repo/rocket",
      model: "gpt-5.1-codex",
      capabilities: CodexProviderCapabilitiesV2,
      createdAt: now,
      updatedAt: now,
      lastError: null,
    },
  });
  yield* happen({ type: "turn-item.updated", threadId: run.threadId, payload: turnItem });
  yield* happen({ type: "runtime-request.updated", threadId: run.threadId, payload: request });
  return { request, turnItem, threadId: run.threadId };
});

const decodeSealed = Schema.decodeUnknownSync(Schema.fromJsonString(PhoneNotificationSealed));

/** What the phone reads from the last notification. */
const shown = (world: World) => {
  const data = world.sent.at(-1)!.data;
  const bytes = Buffer.from(data.sealed!, "base64");
  const decipher = NodeCrypto.createDecipheriv("aes-256-gcm", phoneKey, bytes.subarray(0, 12));
  decipher.setAAD(
    Buffer.from(
      JSON.stringify([data.kind, data.environmentId, data.threadId, data.alertId, data.sentAt]),
    ),
  );
  decipher.setAuthTag(bytes.subarray(-16));
  return decodeSealed(
    Buffer.concat([decipher.update(bytes.subarray(12, -16)), decipher.final()]).toString(),
  );
};

const asked = Effect.fn(function* (world: World, run: OrchestrationV2Run) {
  const request = yield* ask(run);
  yield* settle;
  return { ...request, buttons: shown(world).answer! };
});

const press = Effect.fn(function* (token: string) {
  return yield* (yield* PhoneApprovalAnswers.PhoneApprovalAnswers).answer(token);
});

const stored = Effect.fn(function* (threadId: ThreadId, requestId: RuntimeRequestId) {
  const projections = yield* ProjectionStore.ProjectionStoreV2;
  return (yield* projections.getRuntimeResponseContext(threadId, requestId)).request!;
});

it.effect("allows or declines exactly once, and repeats its answer", () => {
  const world = makeWorld();
  return Effect.gen(function* () {
    const run = yield* start();
    const first = yield* asked(world, run);
    const { answer: _buttons, ...content } = shown(world);
    assert.deepStrictEqual(content, {
      v: 1,
      project: "Rocket",
      title: "Fix the launch",
      detail: "git push origin main",
    });
    assert.strictEqual(yield* press(first.buttons.allow), "allowed");
    assert.strictEqual((yield* stored(first.threadId, first.request.id)).decision, "accept");
    assert.strictEqual(yield* press(first.buttons.allow), "allowed");
    assert.strictEqual(yield* press(first.buttons.decline), "already_answered");

    const second = yield* asked(world, run);
    assert.deepStrictEqual(
      yield* Effect.all(
        [press(second.buttons.decline), press(second.buttons.allow), press(second.buttons.decline)],
        { concurrency: "unbounded" },
      ),
      ["declined", "already_answered", "declined"],
    );
    assert.strictEqual((yield* stored(second.threadId, second.request.id)).decision, "decline");
    assert.strictEqual(yield* press("unknown"), "expired");
  }).pipe(Effect.provide(layerTest(world)));
});

it.effect("never approves what was answered, changed, expired or may no longer be answered", () => {
  const world = makeWorld();
  return Effect.gen(function* () {
    const run = yield* start();
    const orchestrator = yield* Orchestrator.OrchestratorV2;
    const notifications = yield* PhoneNotifications.PhoneNotifications;

    const elsewhere = yield* asked(world, run);
    // In the app, with the same decision as the button.
    yield* orchestrator.dispatch({
      type: "runtime-request.respond",
      commandId: CommandId.make(nextId("command")),
      threadId: elsewhere.threadId,
      requestId: elsewhere.request.id,
      decision: "accept",
    });
    assert.strictEqual(yield* press(elsewhere.buttons.allow), "already_answered");

    const changed = yield* asked(world, run);
    yield* happen({
      type: "turn-item.updated",
      threadId: changed.threadId,
      payload: { ...changed.turnItem, prompt: "rm -rf /" },
    });
    assert.strictEqual(yield* press(changed.buttons.allow), "changed");

    const gone = yield* asked(world, run);
    yield* happen({
      type: "runtime-request.updated",
      threadId: gone.threadId,
      payload: { ...gone.request, status: "expired", resolvedAt: yield* DateTime.now },
    });
    assert.strictEqual(yield* press(gone.buttons.allow), "expired");

    const waiting = yield* asked(world, run);
    const stillPending = Effect.map(stored(waiting.threadId, waiting.request.id), (request) =>
      assert.strictEqual(request.status, "pending"),
    );
    world.scopes = ["orchestration:read"];
    assert.strictEqual(yield* press(waiting.buttons.allow), "not_allowed");
    world.scopes = undefined;
    assert.strictEqual(yield* press(waiting.buttons.allow), "not_allowed");
    world.scopes = ["orchestration:operate"];
    yield* TestClock.adjust("4 hours");
    assert.strictEqual(yield* press(waiting.buttons.allow), "expired");
    yield* stillPending;

    const unregistered = yield* asked(world, run);
    yield* notifications.unregister(phone);
    assert.strictEqual(yield* press(unregistered.buttons.allow), "expired");
    assert.strictEqual(
      (yield* stored(unregistered.threadId, unregistered.request.id)).status,
      "pending",
    );
  }).pipe(Effect.provide(layerTest(world)));
});

it.effect("can be pressed again when an answer did not arrive or its reply was lost", () => {
  const world = makeWorld();
  return Effect.gen(function* () {
    const run = yield* start();
    const failing = yield* asked(world, run);
    for (const fault of ["fails", "refused"] as const) {
      world.dispatch = fault;
      assert.strictEqual(yield* press(failing.buttons.allow), "failed");
    }
    // Nothing was answered, so the user may also change their mind.
    assert.strictEqual(yield* press(failing.buttons.decline), "declined");
    assert.strictEqual(yield* press(failing.buttons.allow), "already_answered");

    const refused = yield* asked(world, run);
    world.dispatch = "refused";
    assert.strictEqual(yield* press(refused.buttons.allow), "failed");
    assert.strictEqual(yield* press(refused.buttons.allow), "allowed");

    const lost = yield* asked(world, run);
    world.dispatch = "reply lost";
    assert.strictEqual(yield* press(lost.buttons.allow), "allowed");
    assert.strictEqual(yield* press(lost.buttons.allow), "allowed");

    // Given, but nobody can tell: never "nothing was answered".
    const unread = yield* asked(world, run);
    world.dispatch = "unreadable";
    assert.strictEqual(yield* press(unread.buttons.allow), "unknown");
    assert.strictEqual(yield* press(unread.buttons.allow), "unknown");
  }).pipe(Effect.provide(layerTest(world)));
});

it.effect("answers a worker's request in the worker, from the alert under its parent", () => {
  const world = makeWorld();
  return Effect.gen(function* () {
    const run = yield* start();
    const orchestrator = yield* Orchestrator.OrchestratorV2;
    const projections = yield* ProjectionStore.ProjectionStoreV2;
    yield* orchestrator.dispatch({
      type: "delegated_task.request",
      commandId: CommandId.make(nextId("command")),
      parentThreadId: run.threadId,
      parentRunId: run.id,
      parentNodeId: run.rootNodeId!,
      task: "Research",
      completionWake: "settled_only",
      modelSelection,
      runtimeMode: "full-access",
      interactionMode: "default",
      createdBy: "agent",
      creationSource: "mcp",
    });
    const child = (yield* projections.getThreadProjection(run.threadId)).subagents[0]!
      .childThreadId!;
    const childRun = (yield* projections.getThreadRecords(child, ["runs"])).runs[0]!;
    const request = yield* asked(world, childRun);
    assert.strictEqual(world.sent.at(-1)!.data.threadId, run.threadId);
    assert.strictEqual(shown(world).title, "Fix the launch");
    assert.strictEqual(yield* press(request.buttons.allow), "allowed");
    assert.strictEqual((yield* stored(child, request.request.id)).status, "resolved");
  }).pipe(Effect.provide(layerTest(world)));
});

it.effect("shows a question and a secret card without buttons", () => {
  const world = makeWorld();
  return Effect.gen(function* () {
    const run = yield* start();
    const question = (text: string) => ({
      id: text,
      header: "Pick",
      question: text,
      options: [],
    });
    yield* ask(
      run,
      { type: "user_input_request", questions: [question("Which one?"), question("When?")] },
      { kind: "user_input" },
    );
    yield* settle;
    assert.strictEqual(shown(world).detail, "Which one? +1");
    assert.isUndefined(shown(world).answer);

    const other = yield* start();
    const now = yield* DateTime.now;
    yield* happen({
      type: "turn-item.updated",
      threadId: other.threadId,
      payload: {
        id: TurnItemId.make(nextId("card")),
        threadId: other.threadId,
        runId: other.id,
        nodeId: other.rootNodeId!,
        providerThreadId: null,
        providerTurnId: null,
        nativeItemRef: null,
        parentItemId: null,
        ordinal: ++sequence,
        status: "waiting",
        title: "Deploy key",
        startedAt: now,
        completedAt: null,
        updatedAt: now,
        type: "secret_request",
        label: "Deploy key",
        reason: "To publish the release",
        secretStatus: "pending",
      },
    });
    yield* settle;
    assert.strictEqual(shown(world).detail, "Deploy key\nTo publish the release");
    assert.isUndefined(shown(world).answer);
  }).pipe(Effect.provide(layerTest(world)));
});

it.effect("offers buttons only for a plain live approval", () => {
  const world = makeWorld();
  return Effect.gen(function* () {
    const { request, turnItem } = yield* ask(yield* start());
    const facts = (item: object = {}, change: object = {}) =>
      approvalFacts(
        { ...request, ...change } as OrchestrationV2RuntimeRequest,
        { ...turnItem, ...item } as OrchestrationV2TurnItem,
      );
    const option = (decision: string, warning?: string) => ({
      decision,
      label: decision,
      ...(warning === undefined ? {} : { warning }),
    });
    assert.isTrue(facts()?.answerable);
    assert.isTrue(
      facts({ options: [option("accept"), option("decline"), option("acceptAlways", "Risky")] })
        ?.answerable,
    );
    assert.strictEqual(facts({ appName: "Linear" })?.detail, "Linear: git push origin main");
    assert.strictEqual(
      facts({ prompt: undefined, reason: "Writes a file" })?.detail,
      "Writes a file",
    );
    for (const [name, item, change] of [
      ["no text", { prompt: "​" }, {}],
      ["no decline", { options: [option("accept"), option("cancel")] }, {}],
      ["no accept", { options: [option("acceptForSession"), option("decline")] }, {}],
      ["warned", { options: [option("accept", "Risky"), option("decline")] }, {}],
      ["resolved", {}, { status: "resolved" }],
      ["message only", {}, { responseCapability: { type: "message" } }],
      ["not resumable", {}, { responseCapability: { type: "not_resumable", reason: "gone" } }],
      ["user only", {}, { userOnly: true }],
      ["question", {}, { kind: "user_input" }],
      ["tool call", {}, { kind: "dynamic_tool_call" }],
      ["sign in", {}, { kind: "auth_refresh" }],
    ] as const) {
      assert.isFalse(facts(item, change)?.answerable, name);
    }
    assert.isUndefined(facts({ type: "user_input_request" }));
  }).pipe(Effect.provide(layerTest(world)));
});

it.effect("answers over HTTP from the body alone, and records no token", () => {
  const world = makeWorld();
  const recorded: Array<unknown> = [];
  const layerRecording = Layer.mergeAll(
    Logger.layer([
      Logger.make(({ message, cause, fiber }) => {
        recorded.push(message, String(cause), fiber.getRef(References.CurrentLogAnnotations));
      }),
    ]),
    Layer.succeed(Tracer.Tracer)(
      Tracer.make({
        span: (options) => {
          const span = new Tracer.NativeSpan(options);
          recorded.push(span);
          return span;
        },
      }),
    ),
  );
  return Effect.gen(function* () {
    const run = yield* start();
    const { buttons } = yield* asked(world, run);
    // Run on this fiber, so the route reads the test clock.
    const app = yield* HttpRouter.toHttpEffect(PhoneNotificationHttp.layer);
    const post = Effect.fnUntraced(function* (body: string) {
      const response = yield* app.pipe(
        Effect.provideService(
          HttpServerRequest.HttpServerRequest,
          HttpServerRequest.fromWeb(
            new Request(`http://server${PHONE_NOTIFICATION_ANSWER_PATH}`, {
              method: "POST",
              headers: { "content-type": "application/json" },
              body,
            }),
          ),
        ),
      );
      const web = HttpServerResponse.toWeb(response);
      return [web.status, yield* Effect.promise(() => web.json())];
    });
    const reply = (result: string) => ({ type: "t3.phone-notification-answer", result });

    for (const body of [
      `{"token":"${buttons.allow}"`,
      `{"token":1}`,
      `{"token":"${buttons.allow}","padding":"${"x".repeat(2000)}"}`,
    ]) {
      assert.deepStrictEqual(yield* post(body), [400, reply("failed")]);
    }
    assert.deepStrictEqual(yield* post(`{"token":"nobody"}`), [200, reply("expired")]);
    world.dispatch = "fails";
    assert.deepStrictEqual(yield* post(`{"token":"${buttons.allow}"}`), [200, reply("failed")]);
    assert.deepStrictEqual(yield* post(`{"token":"${buttons.allow}"}`), [200, reply("allowed")]);

    const unread = yield* asked(world, run);
    world.dispatch = "unreadable";
    assert.deepStrictEqual(yield* post(`{"token":"${unread.buttons.allow}"}`), [
      500,
      reply("failed"),
    ]);

    const text = JSON.stringify(recorded, (_key, value) =>
      value instanceof Map ? [...value] : typeof value === "bigint" ? String(value) : value,
    );
    assert.include(text, "notification answer");
    for (const secret of [buttons.allow, buttons.decline, phoneKey.toString("base64")]) {
      assert.notInclude(text, secret);
    }
  }).pipe(Effect.scoped, Effect.provide(Layer.merge(layerRecording, layerTest(world))));
});
