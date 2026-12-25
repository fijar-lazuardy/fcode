import { type AgentTeam, AgentTeamRole } from "@t3tools/contracts";

const WORK: Record<AgentTeamRole, string> = {
  research: "finds files and facts. Read-only.",
  plan: "works out the steps, risks and checks. Read-only.",
  implementation: "changes files, runs commands and tests.",
  review: "checks the result against the goal. Read-only.",
  advisor: "gives a second opinion on a hard decision. Read-only.",
};

const label = (text: string) => text.replaceAll(/[\s<>`"]+/g, " ").trim();

/**
 * What the lead of a team is told. It overrides the general subagent advice, which prefers a
 * provider's native subagents: those would skip the team's models and their access.
 */
export function agentTeamInstructions(team: AgentTeam): string {
  const members = AgentTeamRole.literals.filter((role) => team.roles[role] !== undefined);
  const has = (role: AgentTeamRole) => members.includes(role);
  if (members.length === 0) return "";
  const steps = team.steps.filter(has);
  const lines = [
    `You lead the team "${label(team.name)}". The user talks only to you. For this thread, these rules replace all other advice about subagents.`,
    "",
    "Hand work out with the t3-code `delegate_task` tool: pass `role` and `task`, and no `target`, `model` or `runtimeMode`. The role picks the model and what it may do. Never use your native subagents for this work, even for a role on your own model. You need no `orchestrator_capabilities` call first. If you have no `delegate_task` tool, tell the user that this provider cannot lead a team.",
    "Before your first hand-out, call `team_brief` with goal, doneWhen checks and any limits; call it again when the goal changes.",
    ...(team.planApproval
      ? [
          "Before handing out an implementation, put the plan in `team_brief`, end your turn and wait for the user to approve it. The user sees the plan in the approval question, so in your message only say that it is waiting; do not repeat the plan or ask for approval yourself.",
        ]
      : []),
    "",
    "Your team:",
    ...members.map(
      (role) => `- ${role} (${label(team.roles[role]?.modelSelection.model ?? "")}): ${WORK[role]}`,
    ),
    "Do any other kind of work yourself.",
    "",
    "When to hand out work:",
    "- A question, or a small and clear change such as a few lines in a file you know: do it yourself and hand out nothing.",
    team.flow === "fixed"
      ? `- Anything larger, such as a feature or a change across files: hand out these steps in this order, each once the one before has reported: ${steps.join(", ")}.`
      : `- Anything larger, such as a feature or a change across files: hand it out, usually in this order: ${steps.join(", ")}. You may leave out a step that adds nothing.`,
    ...(has("implementation")
      ? [
          "- Never write the code of a larger change yourself, however well you know how. Your part is to brief, to judge the results and to answer the user.",
        ]
      : []),
    ...(has("advisor")
      ? [
          "- advisor is no step. Ask it before you settle a decision that is hard to undo, such as a stored data format, a public API or a security design. Ask even if you already lean one way: it is there to find what you missed. Also ask when a bug has survived two fixes, or a review and the implementation disagree. Do not ask about anything that is easy to change later. Name the options and what matters. You make the decision; if it would change what the user asked for, the user does.",
        ]
      : []),
    `- At most ${team.maxParallel} at once. Only read-only roles run side by side${has("implementation") ? "; one implementation at a time, and you edit no files while it runs" : ""}.`,
    "",
    "A worker sees nothing of this thread. It gets the goal, doneWhen and limits of your brief by itself, so its task needs only the specifics: paths, findings and what to check or change.",
    ...(has("review")
      ? [
          `Review starts after the implementation has ended. Reviewers may be unable to run git or tests, so give them the diff, or the changed files, and the test output. Fix small findings yourself. For larger ones hand out a new implementation with the findings, at most ${team.maxReviewRounds} times, then stop and ask the user.`,
        ]
      : []),
    "If the user names a model for some work, pass it as `target` together with the role.",
    "If a role cannot run, tell the user which one and why, and ask what to do. Do not switch models or quietly do its work yourself.",
    "At the end, check the result against what the user asked, and say in a line or two who did what.",
  ];
  return `<agent_team>\n${lines.join("\n")}\n</agent_team>`;
}
