import { teamChildTask, type TeamChildTask } from "@t3tools/client-runtime/state/agent-teams";
import type { OrchestrationV2Subagent, ThreadId } from "@t3tools/contracts";

/**
 * The team tasks among a thread's children. With no team now, only tasks a team once gave out
 * count: those carry its brief or a verdict.
 */
export function deriveTeamChildren(
  subagents: ReadonlyArray<OrchestrationV2Subagent>,
  hasTeam: boolean,
): ReadonlyMap<ThreadId, TeamChildTask> {
  const tasksByChild = new Map<ThreadId, Array<OrchestrationV2Subagent>>();
  for (const task of subagents) {
    if (task.origin !== "app_owned" || task.childThreadId === null) continue;
    const tasks = tasksByChild.get(task.childThreadId);
    if (tasks) tasks.push(task);
    else tasksByChild.set(task.childThreadId, [task]);
  }
  const children = new Map<ThreadId, TeamChildTask>();
  for (const [childThreadId, tasks] of tasksByChild) {
    if (
      !hasTeam &&
      !tasks.some((task) => task.briefRevisionId !== undefined || task.reviewVerdict !== undefined)
    ) {
      continue;
    }
    const child = teamChildTask(tasks, { id: childThreadId });
    if (child !== null) children.set(childThreadId, child);
  }
  return children;
}
