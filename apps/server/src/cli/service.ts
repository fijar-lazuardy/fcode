import * as Console from "effect/Console";
import * as Effect from "effect/Effect";
import * as Layer from "effect/Layer";
import * as Option from "effect/Option";
import * as Schema from "effect/Schema";
import { Command, Flag, Prompt } from "effect/cli";
import * as CliError from "effect/cli/CliError";
import { FetchHttpClient } from "effect/http";

import * as ProcessRunner from "../processRunner.ts";
import * as LokalService from "../service/LokalService.ts";

const hostFlag = Flag.String("host").pipe(
  Flag.withDescription("Address the server listens on."),
  Flag.optional,
);
const portFlag = Flag.String("port").pipe(
  Flag.withDescription("Port the server listens on."),
  Flag.optional,
);
const yesFlag = Flag.Boolean("yes").pipe(
  Flag.withDescription("Do not ask before restarting or removing the service."),
  Flag.withDefault(false),
);

const makePrompts = Effect.gen(function* () {
  if (!process.stdin.isTTY || !process.stdout.isTTY) return undefined;
  const context = yield* Effect.context<Prompt.Environment>();
  const ask = <A>(prompt: Prompt.Prompt<A>) =>
    Prompt.run(prompt).pipe(
      Effect.provide(context),
      Effect.mapError(() => new LokalService.ServiceDeclinedError()),
    );
  return {
    // No `default`: the prompt would pre-fill it, and typing would append to it.
    text: (input) =>
      ask(
        Prompt.String({
          message: input.message,
          validate: (typed) => {
            const value = typed.trim() || input.value;
            const problem = input.problem(value);
            return problem === undefined ? Effect.succeed(value) : Effect.fail(problem);
          },
        }),
      ),
    confirm: (input) => ask(Prompt.Confirm(input)),
  } satisfies LokalService.ServicePrompts;
});

const serviceLayer = LokalService.layer.pipe(
  Layer.provide(ProcessRunner.layer),
  Layer.provide(FetchHttpClient.layer),
);

const withService = Effect.fn("cli.withService")(function* <A, R>(
  use: (
    service: LokalService.LokalService["Service"],
  ) => Effect.Effect<A, LokalService.ServiceError, R>,
) {
  return yield* LokalService.LokalService.pipe(
    Effect.flatMap(use),
    Effect.mapError((cause) => new CliError.UserError({ cause, userMessage: cause.message })),
    Effect.provide(serviceLayer),
  );
});

const installCommand = Command.make("install", {
  host: hostFlag,
  port: portFlag,
  node: Flag.String("node").pipe(
    Flag.withDescription("Node binary the service runs, for a build from source."),
    Flag.optional,
  ),
  baseDir: Flag.String("base-dir").pipe(
    Flag.withDescription("Data directory (default ~/.lokal, or ~/.fcode if only that exists)."),
    Flag.optional,
  ),
  activate: Flag.Boolean("activate").pipe(
    Flag.withDescription("For the install script: switch to this version, or back if it fails."),
    Flag.withDefault(false),
  ),
  yes: yesFlag,
}).pipe(
  Command.withDescription(
    "Install or update the systemd user service, then start it. An existing unit keeps its address and other settings.",
  ),
  Command.withHandler((flags) =>
    Effect.gen(function* () {
      const prompts = yield* makePrompts;
      yield* withService((service) =>
        service.install({
          host: Option.getOrUndefined(flags.host),
          port: Option.getOrUndefined(flags.port),
          node: Option.getOrUndefined(flags.node),
          baseDir: Option.getOrUndefined(flags.baseDir),
          activate: flags.activate,
          yes: flags.yes,
          prompts,
        }),
      );
    }),
  ),
);

const setCommand = Command.make("set", { host: hostFlag, port: portFlag, yes: yesFlag }).pipe(
  Command.withDescription("Change the service's host and port, and restart it."),
  Command.withHandler((flags) =>
    Effect.gen(function* () {
      const prompts = yield* makePrompts;
      yield* withService((service) =>
        service.set({
          host: Option.getOrUndefined(flags.host),
          port: Option.getOrUndefined(flags.port),
          yes: flags.yes,
          prompts,
        }),
      );
    }),
  ),
);

const encodeStatus = Schema.encodeSync(Schema.fromJsonString(Schema.Unknown));

const formatStatus = (status: LokalService.ServiceStatus) =>
  [
    `Unit:    ${status.unitPath}`,
    `State:   ${status.state}`,
    `Host:    ${status.host ?? "-"}`,
    `Port:    ${status.port ?? "-"}`,
    `URL:     ${status.url ?? "-"}`,
    `Program: ${status.program ?? "-"}`,
    `Version: ${status.version ?? "- (server not answering)"}`,
  ].join("\n");

const statusCommand = Command.make("status", {
  json: Flag.Boolean("json").pipe(Flag.withDescription("Print JSON."), Flag.withDefault(false)),
}).pipe(
  Command.withDescription("Show the service's state and address."),
  Command.withHandler((flags) =>
    Effect.gen(function* () {
      const status = yield* withService((service) => service.status);
      yield* Console.log(flags.json ? encodeStatus(status) : formatStatus(status));
    }),
  ),
);

const uninstallCommand = Command.make("uninstall", {
  onlyUnder: Flag.String("only-under").pipe(
    Flag.withDescription("Do nothing unless the service runs something in this directory."),
    Flag.optional,
  ),
  yes: yesFlag,
}).pipe(
  Command.withDescription("Stop and remove the service. Data in ~/.lokal stays."),
  Command.withHandler((flags) =>
    Effect.gen(function* () {
      const prompts = yield* makePrompts;
      yield* withService((service) =>
        service.uninstall({
          onlyUnder: Option.getOrUndefined(flags.onlyUnder),
          yes: flags.yes,
          prompts,
        }),
      );
    }),
  ),
);

export const serviceCommand = Command.make("service").pipe(
  Command.withDescription("Manage the Lokal systemd user service (Linux)."),
  Command.withSubcommands([installCommand, statusCommand, setCommand, uninstallCommand]),
);
