import * as Effect from "effect/Effect";
import { Command } from "effect/cli";
import * as CliError from "effect/cli/CliError";

// fc runs from its repo build; the upstream installer would put stock T3 Code in its place.
export const installCommand = Command.make("install").pipe(
  Command.withDescription("Not supported in fc. Build fc from its repo instead."),
  Command.withHandler(() =>
    Effect.fail(
      new CliError.UserError({
        cause: "install",
        userMessage: "fc has no installer. Run fc from its repo build (apps/server/dist/bin.mjs).",
      }),
    ),
  ),
);
