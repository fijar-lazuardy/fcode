# Scripts and outside agents

You can start and steer threads from the command line, without the apps. Use it in your own scripts, or
let an agent that Lokal didn't start, such as Claude Code in your terminal, run these commands.

Run them on the server's machine, as the user that runs Lokal:

```sh
id=$(lokal thread start . "Find why the tests are slow")
lokal thread send "$id" "Now fix it" --wait
lokal thread show "$id"
lokal thread list
```

`.` means the project that contains the current folder; a project id also works. A new thread uses the
project's default model and permission mode.

- `--worktree <base-branch>` gives the thread its own worktree.
- `--provider <instance-id> --model <slug>` picks the model, and `--option id=value` a model option, such
  as `--option effort=high`.
- `--title` names the thread. `--generate-title` has the name written for you.
- `--wait` prints the agent's reply. It exits with 1 when the run fails and 2 when the agent waits for an
  answer.
- `--json` prints the result as JSON.
- `-` as the message reads it from standard input.

`send` never interrupts: a busy thread gets the message as its next turn.

## Connect over MCP

Lokal can't connect outside agents through its MCP address yet: signing in needs a web page that Lokal
doesn't have. Use the commands above.

Agents that run inside Lokal need no setup. They already have tools to start and message threads, hand
out work and schedule tasks. To work on another of your machines, [link it](./remote-access.md#link-two-servers).
