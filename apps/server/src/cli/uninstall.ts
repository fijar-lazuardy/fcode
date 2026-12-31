import * as Effect from "effect/Effect";
import { Command } from "effect/cli";
import * as CliError from "effect/cli/CliError";

export const uninstallCommand = Command.make("uninstall").pipe(
  Command.withDescription("Moved to `fcode service uninstall`."),
  Command.withHandler(() =>
    Effect.fail(
      new CliError.UserError({
        cause: "uninstall",
        userMessage: "To remove the background service, run `fcode service uninstall`.",
      }),
    ),
  ),
);
