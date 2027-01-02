# Agent teams

A team lets several models work on one task, each on the part it is good at. You talk to one
agent, the lead. It hands research, planning, coding and review to the models you picked, checks
what comes back and answers you.

Each role can be any model of any provider your server is signed in to. For example, Claude can
lead while Gemini writes the code and Codex reviews it, all on the subscriptions you already have.

## Roles

| Role               | What it does                                         | Can change files                       |
| ------------------ | ---------------------------------------------------- | -------------------------------------- |
| **Lead**           | Talks to you, hands out the work, judges the results | As the thread's permission mode allows |
| **Research**       | Finds files and facts                                | No                                     |
| **Planning**       | Works out the steps and risks                        | No                                     |
| **Implementation** | Makes the changes                                    | Yes                                    |
| **Review**         | Checks the changes against the goal                  | No                                     |
| **Advisor**        | Gives a second opinion on hard decisions             | No                                     |

Only the lead is required. A role without a model is work the lead does itself, so a team can be as
small as a lead and a reviewer.

Read-only is not enforced for every provider. When it isn't, the role shows **This provider may
still change files.**

## Set up a team

1. Sign in to the providers you want to use. See [Install Lokal](./install.md#providers).
2. In the desktop app or on your phone, open **Settings → Teams** and choose **Add team**.
3. Pick the **Lead**, then a model for each role you want to hand out.
4. Turn on **Use for new threads** to make it the team new threads start with.

To give a role backups, pick its model, then choose **Add backup**. Models are numbered in the order they
are tried, and number 1 is the first choice.

- **In the desktop app**, drag a model's number to move it, or select the number and press the up or down
  arrow key. The menu beside a model can also move or remove it. If you pick a model the role already
  has, the two swap places, and each keeps its own settings.
- **On your phone**, use the buttons beside a model to move it up or down, or to remove it.

Under **Instructions** you can tell a role how to work, such as "list file paths with line numbers".
You can duplicate a team to try a variation, or delete one: its threads go on with their own model.

Teams belong to one server. If you use several servers, set up teams on each.

### A good first team

Give the lead and the reviewer your strongest models, ideally from two different providers, since a
second provider tends to notice other mistakes than the one that wrote the code. Use a fast or cheap
model for research. Leave **Ask me before changing files** on until you trust how the team plans.

## Choose the team for a project or thread

- **A project:** in the desktop app, right-click the project, choose **Project settings…** and set
  its team. On the phone, open **Settings**, pick the project in the filter at the top, then open
  **Threads**. A project can follow the server, use another team, or use none.
- **A thread:** in the desktop app, choose a team from the **+** menu in the message box (the active team
  shows as a removable chip above the text), or use the thread's settings on the phone. Choosing a team
  switches the thread to that team's lead model. **No team** goes back to one model for everything.

## Work with a team

Write to the lead as you would to any agent. For a question or a small fix it usually answers or does
the work itself. For something larger it hands out the parts.

### Approve the plan

Before the team changes files, the lead shows a plan: the goal, the checks that say when it is done,
and any limits. Research and review can start before that; changes wait for you.

- **Approve plan** lets the work start.
- **Request changes** sends your remarks to the lead.
- **Edit** lets you change the goal, checks, limits or plan and approve your own version.

If the lead later changes the goal or the plan, it asks again. To let a team start without asking,
turn off **Ask me before changing files** for that team. This does not replace
[permission modes](./permission-modes.md), which still decide when a single command or edit needs
your approval.

### Follow the work

Every piece of work runs in its own thread, listed above the message box with its role, model and
what it is doing. Open one to read along. Their approvals and questions appear in the main thread, so
you can answer everything in one place.

Only one worker changes files at a time. Research, planning and review can run side by side.

### Read the review

The reviewer marks each check **Pass**, **Fail** or **Not verified**. Open the verdict to see its
answer to each check and its findings. After a failed review the lead has the problems fixed and
reviewed again, up to the number of rounds you allow. Then it stops, says what still fails and waits
for your reply.

### Use another model once

Name it in your message, such as "use Sonnet for the review this time". The team itself stays as it
is.

## Change how a team works

| Setting                              | What it does                                                                            | Default |
| ------------------------------------ | --------------------------------------------------------------------------------------- | ------- |
| **Flow**                             | **Auto** lets the lead choose the steps. **Fixed** makes it follow your steps in order. | Auto    |
| **Ask me before changing files**     | The lead shows its plan first.                                                          | On      |
| **Workers at once**                  | How many workers may run at the same time.                                              | 4       |
| **Fix rounds after a failed review** | How often the lead may try to fix things before it has to ask you.                      | 2       |

With a **Fixed** flow the thread shows the steps above the message box. You can skip a step that is not
done yet, and undo that. The lead can't skip one.

## Good to know

- One request can use several subscriptions. Watch them under [Usage](./usage.md).
- A role can have backup models. When its model can't start, is out of quota or at its usage limit,
  or the run fails on a provider or connection error, Lokal continues the same task with the next
  model and says so in the worker's thread. It doesn't switch after a permission or invalid-request
  error, when you stop or cancel the task, or for a model you named yourself. Each model is tried
  once. When none is left, or a role has no backup, the work fails with the reasons and the lead asks
  you.
- A worker sees the goal, the checks and its own task, not your whole conversation. Put what matters in
  the goal.
- A read-only reviewer may be unable to run your tests. The check then says **Not verified**, and the
  lead runs them itself if it can.
- Pi, and an OpenCode server you run yourself, can't lead a team.
