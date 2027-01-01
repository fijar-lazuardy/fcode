# Agent teams

Checks how a team's lead behaves: what it does itself, what it hands out and to which role, when it asks the advisor, whether a Fixed team starts with its first step, what it does after the last review round or a check nobody could verify, and what it does when a role cannot run, with and without a backup model. The text under test is `agentTeamInstructions.ts` in `apps/server/src/orchestration-v2`.

Unlike the other evals, this one starts a real server from this checkout with its own home folder, and real agents work on a copy of the small app in `app/`. It needs no API key. It uses the provider logins of this machine, so runs count against those subscriptions.

## Run

```sh
cd evals
pnpm agent-teams --out runs/teams
pnpm agent-teams --lead claudeAgent:claude-haiku-5-5 --case feature --samples 2 --out runs/teams-haiku
```

- `--lead` and `--worker` are `<provider>:<model>`. Both default to OpenCode's free `big-pickle`, which is enough to iterate on wording. Models follow the text differently, so finish with the model you lead with.
- `--minutes` (default 5) is the limit per case. Most cases stop as soon as the lead has shown its choice; `to-the-end` runs the whole flow and then the app's tests, and needs about 10.
- `results.jsonl` in `--out` has each run's replies, delegated roles, review verdicts, refused hand-outs and problems.
- The Antigravity login is inside Lokal's home folder, which this does not copy, so its models cannot be used here.

## Add a case

Add it to `cases.ts`. `problems` returns what went wrong, and `decided` ends the run early. Keep the pairs together: a case where the lead must hand out work needs one where it must not.
