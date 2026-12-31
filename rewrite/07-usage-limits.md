# 07 — Desktop usage limits page

Status: **done (2026-12-22)**, branch `feat/desktop-usage-limits`.

T3's Usage → Limits view in the desktop app. Client-only: the config stream already carries
`usageLimits` on each provider; opening the page asks for `server.refreshProviders` (at most every
5 minutes; the refresh button always asks).

- `state/usage.go`: decoding, pace, countdowns, window order. Ported from
  `packages/shared/src/usageLimits.ts`.
- `app/usage.go`: the page, reached from the sidebar. Server and provider filters show when there is
  more than one to pick from.

## Different from T3

- One section per account. T3 pools several accounts of one provider into a weighted bar.
- One account on several servers shows once, with the newest good reading.

## Not done

- Cost and Tokens tabs (`server.getUsageSummary`), still **D** in 02d.
- Redeeming a banked reset: the count shows, but `provider.consumeResetCredit` is not wired.
- Hub quota sources (`usageLimitSources`).
- Not run in the real GTK window here; checked with rendered snapshots.
