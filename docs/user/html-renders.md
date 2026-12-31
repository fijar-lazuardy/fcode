# Visual replies

Agents can answer with a page instead of only text: a chart, table, diagram, mockup or collage of
screenshots. Ask for one, such as "show this as a chart". It works with every provider.

On the phone the page shows in the thread. In the desktop app it shows as a card; **Open** shows it in your
browser, which has to be able to reach the server. That link works for an hour.

Pages can't reach Lokal or your session, and links in them open in your browser. Deleting the thread
deletes its pages.

Before showing a page, agents check it in a small browser on the server. The first time, the server
downloads it, about 120 MB. Some Linux servers need [setup](./remote-access.md#browser-host-setup) first.

## MCP apps

Some MCP servers answer with an interactive app. Codex and Claude (2.1.301 or newer) support this, and the
app shows in the thread on the phone. Lokal asks you before an app changes something or posts a message.
