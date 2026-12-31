import * as Effect from "effect/Effect";
import { Command } from "effect/cli";
import * as CliError from "effect/cli/CliError";

// The upstream installer would put stock T3 Code in Lokal's place.
export const installCommand = Command.make("install").pipe(
  Command.withDescription("Moved to `lokal service install`."),
  Command.withHandler(() =>
    Effect.fail(
      new CliError.UserError({
        cause: "install",
        userMessage:
          "To set up the background service, run `lokal service install`. To update Lokal, rerun the installer.",
      }),
    ),
  ),
);
