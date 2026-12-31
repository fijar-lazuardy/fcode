# MCP servers and skills

Give your agents extra tools, or keep a skill away from them. Both are saved on the server, so
every client connected to it sees the same list.

## MCP servers

In the desktop app, open Settings → MCP servers and add either:

- **A command** that Lokal's server machine runs, with its arguments and environment variables.
- **A URL** of an HTTP server, with any headers it needs.

Secret values are not shown again. Leave a field empty to keep its value, or remove the variable
or header to delete it. If you change a server's address to another host, enter its headers again.

Adding or changing a server needs permission to manage providers and to operate agents, because a
command server is a program that runs on the host.

To turn a server on or off for one project's threads, open that project's settings.

## Skills

Settings → Skills lists the skills your providers report. Switch one off and agents are not
offered it. The composer stops suggesting it where the provider hides it.

## When a change applies

Changes apply to agent sessions started after them. A thread that is already running keeps its
tools until its session restarts.

## Which providers

| Provider                                   | MCP servers | Hidden skills |
| ------------------------------------------ | ----------- | ------------- |
| Claude                                     | Yes         | Yes           |
| Codex                                      | Yes         | Yes           |
| OpenCode                                   | Yes         | Yes           |
| Antigravity, Grok, Kiro, fx and ACP agents | Yes         | No            |
| Cursor                                     | Yes         | No            |
| Pi, Muse Code                              | No          | No            |

An agent that does not accept HTTP servers gets the command servers only. Codex keeps its own
entry when `config.toml` has a server of the same name with a different kind of connection. An
OpenCode server you run yourself (version 1) gets no extra servers.

Providers also keep reading their own configuration files; Lokal does not change them.
