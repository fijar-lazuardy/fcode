# Usage and limits

**Usage** shows what your agents used and where your subscription limits stand, across all your servers.

## Cost and tokens

**Cost** and **Tokens** show use over the past 24 hours, 7 days or 30 days. The desktop app breaks it down by
provider, model, project, thread and time; choose a thread to open it. Work done by subagents and
[team](./agent-teams.md) members counts toward the thread that started them.

Costs are estimates at API prices. They are not what your subscription charges.

- **Outside Lokal** is use that no thread accounts for, such as an agent in your own terminal.
- **No price** means the model's price is unknown. A sum with **≥** is a minimum, because part of it has no
  known price.

Lokal reads the history that each provider keeps on the server, and keeps the results for 92 days. Titles
and commit messages written for you are not always in that history.

## Limits

**Limits** shows each subscription's limits and when they refill. The desktop app shows how much is used:
bars fill as you spend, and each row says **Will last until the reset** or **May run out early**. **Cost**
and **Tokens** use stacked bar charts. An account used by several servers shows once.

A thread warns you when its model's provider has a tenth or less left. See
[When a usage limit stops the work](./thread-sidebar.md#when-a-usage-limit-stops-the-work).

What each provider reports:

- **Claude and Codex:** plan limits when you signed in with a subscription. API keys have none.
- **Cursor:** the monthly allowance of the account you signed in with.
- **Grok:** the allowance for the billing period after `grok login`.
- **OpenCode:** OpenCode Go limits, with a Go API key. Not for an OpenCode server you run yourself.
- **Antigravity:** off by default, because reading them may break Google's terms. See
  [Antigravity usage limits](./providers-antigravity.md#usage-limits).
- **Muse Code:** once it has run in a thread since the server started.

A widget for the phone's home screen, **Subscription usage**, shows what is left for Codex and Claude.

## Change prices and models

These settings have no page in the apps. On the server, edit `~/.lokal/userdata/settings.json` and keep what
is already there.

Give a model a price, in US dollars per million tokens:

```json
{
  "usagePriceOverrides": {
    "my-model": { "inputCostPerMillionTokens": 1.5, "outputCostPerMillionTokens": 6 }
  }
}
```

`usageModelFilter` counts only some models, or leaves some out:

```json
{
  "usageModelFilter": {
    "exclude": [{ "provider": "claude", "model": "my-model" }]
  }
}
```

Use `include` to list the only models to count. `usageHistoryRetentionDays` keeps history longer; set a
number of days, or `"unlimited"`.
