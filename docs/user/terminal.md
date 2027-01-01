# Terminal

The phone app has a full terminal on the server's machine. Open it from a thread to work in that thread's
folder. The desktop app shows the output of your [scripts](./project-settings.md#scripts) in the
**Output** tab of the changes panel, but has no terminal to type in.

A device needs [permission](./remote-access.md#give-a-device-fewer-permissions) to use the terminal. It
runs as the user that runs Lokal, so it can do anything that user can.

Long-press the terminal to paste or select text. Each terminal keeps its last 5,000 lines, also after you
disconnect or the server restarts.

## Choose a shell

Lokal uses your default shell. To use another, [set](./install.md#set-environment-variables)
`T3CODE_TERMINAL_SHELL` to its name or full path, without arguments. New terminals then use it. Agents and
scripts that run by themselves keep their own shell.
