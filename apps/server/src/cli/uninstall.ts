import * as Effect from "effect/Effect";
import { Command } from "effect/cli";
import * as CliError from "effect/cli/CliError";

// fc installs nothing itself; its systemd unit is copied in by hand.
export const uninstallCommand = Command.make("uninstall").pipe(
  Command.withDescription("Not supported in fc. Remove the systemd unit by hand instead."),
  Command.withHandler(() =>
    Effect.fail(
      new CliError.UserError({
        cause: "uninstall",
        userMessage:
          "fc has no uninstaller. Run `systemctl --user disable --now fc`, then delete ~/.config/systemd/user/fc.service.",
      }),
    ),
  ),
);
