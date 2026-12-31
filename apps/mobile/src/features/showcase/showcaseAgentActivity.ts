import type {
  EnvironmentProject,
  EnvironmentThreadShell,
} from "@t3tools/client-runtime/state/shell";

type AgentActivityPhase =
  | "starting"
  | "running"
  | "waiting_for_approval"
  | "waiting_for_input"
  | "stale"
  | "completed"
  | "failed";

interface AgentActivityRowProps {
  readonly environmentId: string;
  readonly threadId: string;
  readonly projectTitle: string;
  readonly threadTitle: string;
  readonly phase: AgentActivityPhase;
  readonly status: string;
  readonly deepLink: string;
}

export interface AgentActivityProps {
  readonly activeCount: number;
  readonly activities: ReadonlyArray<AgentActivityRowProps>;
}

const SHOWCASE_AGENT_ACTIVITY_ROWS = [
  { threadId: "pocket-command-center", phase: "waiting_for_approval" },
  { threadId: "beautiful-boot", phase: "waiting_for_input" },
  { threadId: "buttery-suspense", phase: "running" },
  { threadId: "remote-command-center", phase: "completed" },
] as const satisfies ReadonlyArray<{
  readonly threadId: string;
  readonly phase: AgentActivityPhase;
}>;

const STATUS_BY_PHASE: Record<AgentActivityPhase, string> = {
  starting: "Connecting",
  running: "Working",
  waiting_for_approval: "Approval",
  waiting_for_input: "Input",
  stale: "Waiting",
  completed: "Done",
  failed: "Failed",
};

const ACTIVE_PHASES: ReadonlySet<AgentActivityPhase> = new Set([
  "starting",
  "running",
  "waiting_for_approval",
  "waiting_for_input",
]);

/** Returns null until every staged thread and its project have loaded. */
export function buildShowcaseAgentActivity(
  threads: ReadonlyArray<EnvironmentThreadShell>,
  projects: ReadonlyArray<EnvironmentProject>,
): AgentActivityProps | null {
  const rows: AgentActivityRowProps[] = [];
  for (const definition of SHOWCASE_AGENT_ACTIVITY_ROWS) {
    const thread = threads.find((candidate) => String(candidate.id) === definition.threadId);
    const project = thread
      ? projects.find(
          (candidate) =>
            candidate.environmentId === thread.environmentId && candidate.id === thread.projectId,
        )
      : undefined;
    if (!thread || !project) return null;
    const environmentId = String(thread.environmentId);
    rows.push({
      environmentId,
      threadId: definition.threadId,
      projectTitle: project.title,
      threadTitle: thread.title,
      phase: definition.phase,
      status: STATUS_BY_PHASE[definition.phase],
      deepLink: `/threads/${encodeURIComponent(environmentId)}/${encodeURIComponent(definition.threadId)}`,
    });
  }
  return {
    activeCount: rows.filter((row) => ACTIVE_PHASES.has(row.phase)).length,
    activities: rows,
  };
}

function showcaseAgentAlert(activity: AgentActivityProps) {
  const row = activity.activities[0];
  if (!row) return null;
  return {
    title: row.threadTitle,
    body: `${row.status}: ${row.projectTitle}`,
    path: row.deepLink,
    environmentId: row.environmentId,
    threadId: row.threadId,
  };
}

/** The data map the Android notification module renders. */
export function showcaseAndroidActivityData(
  activity: AgentActivityProps,
  now: number,
): Record<string, string> {
  const attentionCount = activity.activities.filter(
    (row) => row.phase === "waiting_for_approval" || row.phase === "waiting_for_input",
  ).length;
  const hero = activity.activities[0];
  const alert = showcaseAgentAlert(activity);
  return {
    t3_kind: "agent_activity",
    updated_at: String(now),
    active: String(activity.activeCount > 0),
    activity_chip: attentionCount > 0 ? "Review" : "Active",
    activity_title: `${activity.activeCount} active agents · ${attentionCount} need attention`,
    activity_phase: hero?.phase ?? "",
    activity_active_count: String(activity.activeCount),
    activity_attention_count: String(attentionCount),
    activity_body: hero ? `${hero.status}: ${hero.threadTitle} · ${hero.projectTitle}` : "",
    ...Object.fromEntries(
      activity.activities.map((row, index) => [
        `activity_line_${index}`,
        [row.status, row.threadTitle, row.projectTitle].join("\t"),
      ]),
    ),
    activity_path: hero?.deepLink ?? "/",
    activity_expires_at: String(now + 2 * 60 * 60_000),
    ...(alert
      ? {
          alert_id: "showcase-alert",
          alert_title: alert.title,
          alert_body: alert.body,
          alert_path: alert.path,
        }
      : {}),
  };
}
