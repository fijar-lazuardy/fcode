# Cursor

Lokal runs Cursor's agent on the server, in your project's folder. You need a paid Cursor plan.

## Sign in

Open **Settings → Providers**, turn on Cursor and choose **Sign in**. Finish on the page that opens; this
works from any device. You can also set `CURSOR_API_KEY` in the provider's environment variables, which is
then used instead.

This sign-in is separate from the Cursor editor and the Cursor CLI. **Change account** and **Sign out** stop
the threads that use it and keep their history. To revoke the key Cursor made for Lokal, delete it from the
API keys in your Cursor dashboard.

## MCP servers and plugins

Cursor loads the servers in `~/.cursor/mcp.json` and the plugins in `~/.cursor/plugins` on the server. A
project's own `.cursor/mcp.json` loads only in **Full access**.

For a server that needs a sign-in, run `agent mcp login <server>` in the project's folder on the server's
machine, then start a new thread. Signing in through the Cursor editor doesn't count.

You can also add servers in Lokal; see [MCP servers and skills](./tools.md).

## Good to know

- Cursor's cloud agents are not available in Lokal.
- Cursor doesn't ask you to approve single actions. In **Full access** it runs without a sandbox; in the
  other [permission modes](./permission-modes.md) its sandbox limits it.
- A message you send while Cursor works reaches the running turn if Cursor accepts it, and otherwise waits
  for the next one. A message with files restarts the turn.
- A fork starts a new Cursor session with a [selection of the conversation](./portable-handoffs.md).
- You can read a Cursor subagent's thread but not write to it.
