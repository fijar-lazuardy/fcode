import { type AgentTeam, AgentTeamRole } from "@t3tools/contracts";

const WORK: Record<AgentTeamRole, string> = {
  research: "finds files and facts. Read-only.",
  plan: "works out the steps, risks and checks. Read-only.",
  implementation: "changes files, runs commands and tests.",
  review: "checks the result against the goal. Read-only.",
  advisor: "gives a second opinion on a hard decision. Read-only.",
};

// Codex cuts a context entry at this size.
const MAX_BYTES = 4_000;

const label = (text: string) => text.replaceAll(/[\s<>`"]+/g, " ").trim();

/**
 * What the lead of a team is told. It overrides the general subagent advice, which prefers a
 * provider's native subagents: those would skip the team's models and their access.
 */
export function agentTeamInstructions(team: AgentTeam): string {
  const fits = (text: string) => new TextEncoder().encode(text).length < MAX_BYTES;
  const full = render(team, "all");
  if (fits(full)) return full;
  const counted = render(team, "count");
  return fits(counted) ? counted : render(team, "none");
}

function render(team: AgentTeam, detail: "all" | "count" | "none"): string {
  const models = (role: AgentTeamRole) => {
    const { modelSelection, fallbacks = [] } = team.roles[role]!;
    const [first, ...rest] = [modelSelection, ...fallbacks].map(({ model }) => label(model));
    if (detail === "none") return "";
    if (rest.length === 0) return ` (${first})`;
    if (detail === "all") return ` (${[first, ...rest].join(", then ")})`;
    return ` (${first}, then ${rest.length} ${rest.length === 1 ? "backup" : "backups"})`;
  };
  const members = AgentTeamRole.literals.filter((role) => team.roles[role] !== undefined);
  const has = (role: AgentTeamRole) => members.includes(role);
  if (members.length === 0) return "";
  const steps = team.steps.filter(has);
  const rounds = team.maxReviewRounds;
  const afterFailure =
    rounds === 0
      ? "start no task that changes files, even if the user asked for a fix beforehand: say what failed and ask the user, whose reply lets you hand work out again."
      : `at most ${rounds} more ${rounds === 1 ? "task" : "tasks"} may change files. Then stop, say what still fails and ask the user, whose reply gives new rounds.`;
  const lines = [
    `You lead the team "${label(team.name)}". The user talks only to you. For this thread, these rules replace all other advice about subagents.`,
    "",
    "Hand work out with the t3-code `delegate_task` tool: pass `role` and `task`, and no `target`, `model` or `runtimeMode`. The role picks the model and what it may do. Never use your native subagents for this work, even for a role on your own model. You need no `orchestrator_capabilities` call first. If you have no `delegate_task` tool, tell the user that this provider cannot lead a team.",
    "Before your first hand-out, call `team_brief` with goal, doneWhen checks and any limits; call it again when the goal changes.",
    ...(team.planApproval && has("implementation")
      ? [
          "Before handing out an implementation, put the plan in `team_brief`, end your turn and wait for the user to approve it. The user sees the plan in the approval question, so in your message only say that it is waiting; do not repeat the plan or ask for approval yourself.",
        ]
      : []),
    "",
    "Your team:",
    ...members.map((role) => `- ${role}${models(role)}: ${WORK[role]}`),
    "Do any other kind of work yourself.",
    "",
    "When to hand out work:",
    "- A question, or a small and clear change such as a few lines in a file you know: do it yourself and hand out nothing.",
    ...(steps.length === 0
      ? []
      : [
          team.flow === "fixed"
            ? `- Anything larger, such as a feature or a change across files: for each new request hand out these steps in order, waiting for each: ${steps.join(", ")}. The server enforces this; only the user can skip a step.`
            : `- Anything larger, such as a feature or a change across files: hand it out, usually in this order: ${steps.join(", ")}. You may leave out a step that adds nothing.`,
        ]),
    ...(has("implementation")
      ? [
          "- Never write the code of a larger change yourself. Your part is to brief, to judge the results and to answer the user.",
        ]
      : []),
    ...(has("advisor")
      ? [
          `- advisor is no step. Ask it before you settle a decision that is hard to undo (a stored data format, a public API, a security design), even if you already lean one way: it is there to find what you missed. Also ask when a bug has survived two fixes${has("review") ? ", or a review and the implementation disagree" : ""}. Not for what is easy to change later. Name the options and what matters. You decide, unless that would change what the user asked for.`,
        ]
      : []),
    `- At most ${team.maxParallel} at once. Only read-only roles run side by side${has("implementation") ? "; one implementation at a time, and you edit no files while it runs" : ""}.`,
    "",
    "A worker sees of this thread only your brief's goal, doneWhen and limits, so its task needs just the specifics: paths, findings and what to check or change.",
    ...(has("review")
      ? [
          `Review only while no task that changes files is running. Give the reviewer the diff or changed files and the test output: it may be unable to run git or tests.${has("implementation") ? "" : " Fix what it finds yourself."}`,
          "A review marks each doneWhen check pass, fail or not verified. No verdict is neither pass nor fail: review once more, then tell the user. Only a new review task re-checks. Check what is not verified yourself if you can (run the tests); say what stays unverified, never that it passed.",
          ...(has("implementation")
            ? [
                `Fix small findings yourself; hand larger ones to a new implementation. After a failed or unverified check, ${afterFailure} Do not get around that with a larger fix of your own, another role or a message to a finished worker.`,
              ]
            : []),
        ]
      : []),
    "If the user names a model for some work, pass it as `target` together with the role.",
    ...(members.some((role) => team.roles[role]?.fallbacks?.length)
      ? [
          "Lokal moves a role to its next model by itself; never switch models yourself. When none is left or a role cannot run, tell the user which and why, and ask what to do. Do not quietly do its work yourself.",
        ]
      : [
          "If a role cannot run, tell the user which one and why, and ask what to do. Do not switch models or quietly do its work yourself.",
        ]),
    "At the end, check the result against what the user asked, and say in a line or two who did what.",
  ];
  return `<agent_team>\n${lines.join("\n")}\n</agent_team>`;
}
