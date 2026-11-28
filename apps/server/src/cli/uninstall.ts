import * as Effect from "effect/Effect";
import { Command } from "effect/cli";
import * as CliError from "effect/cli/CliError";

// fcode installs nothing itself; its systemd unit is copied in by hand.
export const uninstallCommand = Command.make("uninstall").pipe(
  Command.withDescription("Not supported in fcode. Remove the systemd unit by hand instead."),
  Command.withHandler(() =>
    Effect.fail(
      new CliError.UserError({
        cause: "uninstall",
        userMessage:
          "fcode has no uninstaller. Run `systemctl --user disable --now fcode`, then delete ~/.config/systemd/user/fcode.service.",
      }),
    ),
  ),
);
