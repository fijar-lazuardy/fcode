import * as Effect from "effect/Effect";
import { Command } from "effect/cli";
import * as CliError from "effect/cli/CliError";

// fcode runs from its repo build; the upstream installer would put stock T3 Code in its place.
export const installCommand = Command.make("install").pipe(
  Command.withDescription("Not supported in fcode. Build fcode from its repo instead."),
  Command.withHandler(() =>
    Effect.fail(
      new CliError.UserError({
        cause: "install",
        userMessage:
          "fcode has no installer. Run fcode from its repo build (apps/server/dist/bin.mjs).",
      }),
    ),
  ),
);
