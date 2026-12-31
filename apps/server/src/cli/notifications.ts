import * as Console from "effect/Console";
import * as Effect from "effect/Effect";
import * as FileSystem from "effect/FileSystem";
import * as Layer from "effect/Layer";
import * as Option from "effect/Option";
import * as Schema from "effect/Schema";
import { Argument, Command, GlobalFlag } from "effect/cli";

import * as ServerSecretStore from "../auth/ServerSecretStore.ts";
import * as ServerConfig from "../config.ts";
import { parseServiceAccount, SERVICE_ACCOUNT_SECRET } from "../notifications/serviceAccount.ts";
import { expandHomePath } from "../os-jank.ts";
import { authLocationFlags, type CliAuthLocationFlags, resolveCliAuthConfig } from "./config.ts";

const PROBLEMS = {
  json: "It is not a JSON object.",
  type: 'Its "type" is not "service_account".',
  project_id: 'It has no "project_id".',
  client_email: 'It has no "client_email".',
  private_key: 'Its "private_key" is missing or does not parse as an RSA key.',
} as const;

/** Says which part is wrong and never quotes the file. */
export class ServiceAccountFileError extends Schema.TaggedError<ServiceAccountFileError>()(
  "ServiceAccountFileError",
  {
    path: Schema.String,
    problem: Schema.Literals([
      "unreadable",
      "json",
      "type",
      "project_id",
      "client_email",
      "private_key",
    ]),
  },
) {
  override get message(): string {
    return this.problem === "unreadable"
      ? `Could not read ${this.path}.`
      : `${this.path} is not a Firebase service account key. ${PROBLEMS[this.problem]}`;
  }
}

const runWithSecrets = Effect.fn("notifications.runWithSecrets")(function* <A, E, R>(
  flags: CliAuthLocationFlags,
  run: Effect.Effect<A, E, R>,
) {
  const config = yield* resolveCliAuthConfig(flags, yield* GlobalFlag.LogLevel);
  return yield* run.pipe(
    Effect.provide(ServerSecretStore.layer.pipe(Layer.provide(ServerConfig.layer(config)))),
  );
});

const setKeyCommand = Command.make("set-key", {
  ...authLocationFlags,
  file: Argument.String("file").pipe(
    Argument.withDescription("Service account key JSON downloaded from the Firebase console."),
  ),
}).pipe(
  Command.withDescription("Let this server send notifications to your phone."),
  Command.withHandler((flags) =>
    runWithSecrets(
      flags,
      Effect.gen(function* () {
        const fileSystem = yield* FileSystem.FileSystem;
        const path = yield* expandHomePath(flags.file);
        const text = yield* fileSystem
          .readFileString(path)
          .pipe(
            Effect.mapError(() => new ServiceAccountFileError({ path, problem: "unreadable" })),
          );
        const parsed = parseServiceAccount(text);
        if (parsed.account === undefined) {
          return yield* new ServiceAccountFileError({ path, problem: parsed.problem });
        }
        const secrets = yield* ServerSecretStore.ServerSecretStore;
        yield* secrets.set(SERVICE_ACCOUNT_SECRET, new TextEncoder().encode(text));
        yield* Console.log(
          `Saved the key for Firebase project ${parsed.account.projectId}. A running server uses it at once.\n`,
        );
      }),
    ),
  ),
);

const clearKeyCommand = Command.make("clear-key", authLocationFlags).pipe(
  Command.withDescription("Remove the key, so this server sends no notifications."),
  Command.withHandler((flags) =>
    runWithSecrets(
      flags,
      Effect.gen(function* () {
        const secrets = yield* ServerSecretStore.ServerSecretStore;
        yield* secrets.remove(SERVICE_ACCOUNT_SECRET);
        yield* Console.log("Removed the Firebase key.\n");
      }),
    ),
  ),
);

const statusCommand = Command.make("status", authLocationFlags).pipe(
  Command.withDescription("Show whether this server can send notifications."),
  Command.withHandler((flags) =>
    runWithSecrets(
      flags,
      Effect.gen(function* () {
        const secrets = yield* ServerSecretStore.ServerSecretStore;
        const stored = yield* secrets.get(SERVICE_ACCOUNT_SECRET);
        const parsed = Option.map(stored, (bytes) =>
          parseServiceAccount(new TextDecoder().decode(bytes)),
        );
        yield* Console.log(
          Option.match(parsed, {
            onNone: () => "No Firebase key is set.\n",
            onSome: (key) =>
              key.account === undefined
                ? "The stored Firebase key is unreadable. Set it again.\n"
                : `Sending through Firebase project ${key.account.projectId}.\n`,
          }),
        );
      }),
    ),
  ),
);

export const notificationsCommand = Command.make("notifications").pipe(
  Command.withDescription("Set up notifications to your phone."),
  Command.withSubcommands([setKeyCommand, clearKeyCommand, statusCommand]),
);
