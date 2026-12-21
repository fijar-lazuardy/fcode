/**
 * Jira Cloud as an issue tracker. A scope is a project key (`ENG`); an issue key (`ENG-123`) already
 * names its project. State moves go through the issue's transitions, not by setting a status.
 * Bodies convert between ADF and markdown via `./adf.ts`.
 */
import * as DateTime from "effect/DateTime";
import * as Effect from "effect/Effect";
import * as Option from "effect/Option";
import {
  type IssueActor,
  type IssueCapabilities,
  type IssueComment,
  type IssueEvent,
  type IssueState,
  type IssueViewerPermissions,
  type StandaloneIssueTrackerDescriptor,
} from "@t3tools/contracts";
import {
  IssueTrackerError,
  type IssueInvolvementFilter,
  type StandaloneIssueTrackerApi,
  type TrackerIssueSummary,
} from "@t3tools/source-control-core/server/IssueTracker";

import { parseJiraIssueUrl, parseProjectKey } from "../shared/issueUrl.ts";
import { adfToMarkdown, markdownToAdf } from "./adf.ts";
import { CREDENTIAL_FORMAT } from "./credential.ts";
import * as JiraApi from "./JiraApi.ts";

const DESCRIPTOR: StandaloneIssueTrackerDescriptor = {
  tracker: JiraApi.KIND,
  displayName: "Jira",
  host: "atlassian.net",
  scopeNoun: "project",
  credential: {
    label: `Site, email, and API token: ${CREDENTIAL_FORMAT}`,
    helpUrl: "https://id.atlassian.com/manage-profile/security/api-tokens",
  },
};

const CAPABILITIES: IssueCapabilities = {
  create: true,
  edit: true,
  comment: true,
  labels: true,
  assignees: true,
  reactions: false,
  templates: false,
  linkedPullRequests: false,
  events: true,
  search: true,
};

/** Granted by default; Jira refuses with its own message when the account may not do a thing. */
const VIEWER_PERMISSIONS: IssueViewerPermissions = {
  setState: true,
  comment: true,
  edit: true,
  labels: true,
  assignees: true,
};

const COMMENTS_PAGE = 50;
/** Jira's own first standard issue type for a new issue, preferring "Task". */
const PREFERRED_ISSUE_TYPE = "task";

/** `+0000`-style offsets and millisecond precision vary; normalise to a real ISO-8601 instant. */
function toIso(value: string | undefined | null): string {
  if (value === undefined || value === null) return DateTime.formatIso(DateTime.makeUnsafe(0));
  return Option.match(DateTime.make(value), {
    onNone: () => value,
    onSome: DateTime.formatIso,
  });
}

function isDoneCategory(key: string | undefined): boolean {
  return key === "done";
}

function toActor(user: JiraApi.JiraUser | null | undefined): IssueActor | null {
  if (user === null || user === undefined) return null;
  const login = user.accountId ?? user.displayName;
  if (login === undefined || login.length === 0) return null;
  return {
    login,
    name: user.displayName ?? null,
    avatarUrl: user.avatarUrls?.["48x48"] ?? null,
  };
}

function issueUrl(host: string, key: string): string {
  return `https://${host}/browse/${key}`;
}

function toSummary(issue: JiraApi.JiraIssue, host: string): TrackerIssueSummary {
  const fields = issue.fields;
  const category = fields.status?.statusCategory?.key;
  const state: IssueState = isDoneCategory(category)
    ? { category: "closed", name: fields.status?.name ?? "Done", closeReason: "done" }
    : { category: "open", name: fields.status?.name ?? "Open" };
  const assignee = toActor(fields.assignee);
  return {
    key: issue.key,
    displayKey: issue.key,
    title: fields.summary?.trim() || issue.key,
    url: issueUrl(host, issue.key),
    author: toActor(fields.reporter ?? fields.creator),
    state,
    createdAt: toIso(fields.created),
    updatedAt: toIso(fields.updated),
    closedAt: fields.resolutiondate ? toIso(fields.resolutiondate) : null,
    assignees: assignee === null ? [] : [assignee],
    labels: (fields.labels ?? []).map((name) => ({ name, color: null })),
    commentCount: fields.comment?.total ?? 0,
  };
}

function toComment(comment: JiraApi.JiraComment, host: string, key: string): IssueComment {
  return {
    id: comment.id,
    author: toActor(comment.author),
    body: adfToMarkdown(comment.body),
    createdAt: toIso(comment.created),
    url: `${issueUrl(host, key)}?focusedCommentId=${encodeURIComponent(comment.id)}`,
  };
}

/** Changelog entries T3 Code has a vocabulary for; a field it cannot map is dropped. */
function toEvents(histories: ReadonlyArray<JiraApi.JiraHistory>): IssueEvent[] {
  const events: IssueEvent[] = [];
  for (const history of histories) {
    const actor = toActor(history.author);
    const createdAt = toIso(history.created);
    const add = (kind: IssueEvent["kind"], detail: string | null) =>
      events.push({ id: `${history.id}:${kind}`, kind, actor, createdAt, detail });
    for (const item of history.items) {
      switch (item.field) {
        case "status":
          add("state-changed", item.toString?.trim() || null);
          break;
        case "assignee":
          if (item.toString) add("assigned", item.toString);
          else if (item.fromString) add("unassigned", item.fromString);
          break;
        case "summary":
          if (item.toString) add("renamed", item.toString);
          break;
        default:
          break;
      }
    }
  }
  return events;
}

/** Current status plus each transition target, deduped by name, current first. */
function toStates(
  issue: JiraApi.JiraIssue,
  transitions: ReadonlyArray<JiraApi.JiraTransition>,
): IssueState[] {
  const states: IssueState[] = [];
  const seen = new Set<string>();
  const push = (name: string | undefined, categoryKey: string | undefined) => {
    const trimmed = name?.trim();
    if (trimmed === undefined || trimmed.length === 0 || seen.has(trimmed)) return;
    seen.add(trimmed);
    states.push(
      isDoneCategory(categoryKey)
        ? { category: "closed", name: trimmed, closeReason: "done" }
        : { category: "open", name: trimmed },
    );
  };
  push(issue.fields.status?.name, issue.fields.status?.statusCategory?.key);
  for (const transition of transitions) {
    push(transition.to?.name, transition.to?.statusCategory?.key);
  }
  return states;
}

function involvementClause(input: IssueInvolvementFilter): string | null {
  if (input.involvement === "all") return null;
  const viewer = jqlString(input.viewer);
  switch (input.involvement) {
    case "assigned":
      return `assignee = ${viewer}`;
    case "authored":
      return `reporter = ${viewer}`;
    // Jira has no "mentioned" filter; widen it to any direct involvement rather than error.
    case "mentioned":
      return `(assignee = ${viewer} OR reporter = ${viewer})`;
  }
}

/** A JQL quoted string literal with embedded quotes and backslashes escaped. */
function jqlString(value: string): string {
  return `"${value.replace(/\\/g, "\\\\").replace(/"/g, '\\"')}"`;
}

/** A `~` match operand: reserved characters dropped so the query can never break the JQL. */
function jqlText(value: string): string {
  return value
    .replace(/["\\?*~]/g, " ")
    .replace(/\s+/g, " ")
    .trim();
}

function buildJql(
  input: IssueInvolvementFilter & {
    readonly scope: string;
    readonly state: "all" | "open" | "closed";
    readonly query?: string | undefined;
    readonly labels?: ReadonlyArray<string> | undefined;
    readonly assignee?: string | undefined;
    readonly sort: "updated" | "created";
  },
): string {
  const project = input.scope.trim().toUpperCase();
  const clauses: string[] = [`project = ${jqlString(project)}`];
  if (input.state === "open") clauses.push("statusCategory != Done");
  else if (input.state === "closed") clauses.push("statusCategory = Done");
  const involvement = involvementClause(input);
  if (involvement !== null) clauses.push(involvement);
  if (input.assignee !== undefined) clauses.push(`assignee = ${jqlString(input.assignee)}`);
  for (const label of input.labels ?? []) clauses.push(`labels = ${jqlString(label)}`);
  if (input.query !== undefined) {
    const text = jqlText(input.query);
    const or: string[] = [];
    if (text.length > 0)
      or.push(`summary ~ ${jqlString(`${text}*`)}`, `text ~ ${jqlString(`${text}*`)}`);
    const number = /^#?(\d+)$/.exec(input.query.trim());
    if (number !== null) or.push(`key = ${jqlString(`${project}-${number[1]}`)}`);
    if (or.length > 0) clauses.push(`(${or.join(" OR ")})`);
  }
  const order = input.sort === "created" ? "created" : "updated";
  return `${clauses.join(" AND ")} ORDER BY ${order} DESC`;
}

const SEARCH_FIELDS = [
  "summary",
  "status",
  "created",
  "updated",
  "resolutiondate",
  "creator",
  "reporter",
  "assignee",
  "labels",
];

const notFound = (operation: string) =>
  new IssueTrackerError({
    tracker: JiraApi.KIND,
    operation,
    reason: "not-found",
    detail: "Jira has no issue by that key, or this account cannot see it.",
  });

const failed = (operation: string, detail: string) =>
  new IssueTrackerError({ tracker: JiraApi.KIND, operation, reason: "failed", detail });

export const make: Effect.Effect<StandaloneIssueTrackerApi, never, JiraApi.JiraApi> = Effect.gen(
  function* () {
    const jira = yield* JiraApi.JiraApi;

    /** The issue a write names, refused unless its key sits in the bound project. */
    const requireScopeIssue = (operation: string, input: { scope: string; key: string }) => {
      const project = parseProjectKey(input.key);
      if (project === null) return Effect.fail(notFound(operation));
      const scope = input.scope.trim().toUpperCase();
      return project === scope
        ? Effect.succeed(input.key.trim().toUpperCase())
        : Effect.fail(
            failed(operation, `${input.key} belongs to Jira project ${project}, not ${scope}.`),
          );
    };

    /** One assignee at most: Jira issues have a single assignee. Returns its accountId, or null. */
    const resolveAssignee = (
      operation: string,
      scope: string,
      assignees: ReadonlyArray<string>,
    ): Effect.Effect<string | null, IssueTrackerError> => {
      const [first, ...rest] = assignees;
      if (first === undefined) return Effect.succeed(null);
      if (rest.length > 0)
        return Effect.fail(failed(operation, "A Jira issue has one assignee at most."));
      return jira.assignableUsers(scope).pipe(
        Effect.flatMap((users) => {
          const match = users.find(
            (user) =>
              user.accountId === first || user.displayName?.toLowerCase() === first.toLowerCase(),
          );
          return match?.accountId === undefined
            ? Effect.fail(failed(operation, `"${first}" cannot be assigned to issues in ${scope}.`))
            : Effect.succeed(match.accountId);
        }),
      );
    };

    const requireProject = (operation: string, scope: string) =>
      jira.getProject(scope.trim().toUpperCase()).pipe(
        Effect.filterOrFail(
          (project): project is NonNullable<typeof project> => project !== null,
          () => failed(operation, `No Jira project has the key "${scope}".`),
        ),
      );

    const api: StandaloneIssueTrackerApi = {
      kind: JiraApi.KIND,
      capabilities: CAPABILITIES,
      standalone: DESCRIPTOR,
      parseIssueUrl: parseJiraIssueUrl,

      probeCredential: (token) =>
        jira.probe(token).pipe(
          Effect.map((result) => ({
            account: result.viewer.displayName,
            workspace: result.host,
            scopes: result.scopes,
          })),
        ),

      getViewer: () => jira.myself().pipe(Effect.map((viewer) => viewer.accountId)),

      listIssues: Effect.fn("JiraIssueTracker.listIssues")(function* (input) {
        const host = yield* jira.host();
        const page = yield* jira.search({
          jql: buildJql(input),
          fields: SEARCH_FIELDS,
          maxResults: input.limit,
          nextPageToken: input.cursor,
        });
        return {
          items: page.issues.map((issue) => toSummary(issue, host)),
          nextCursor: page.nextPageToken,
        };
      }),

      getIssue: Effect.fn("JiraIssueTracker.getIssue")(function* (input) {
        const key = input.key.trim().toUpperCase();
        const [host, issue] = yield* Effect.all([jira.host(), jira.getIssue(key, COMMENTS_PAGE)], {
          concurrency: 2,
        });
        if (issue === null) return yield* notFound("getIssue");
        const [me, transitions] = yield* Effect.all(
          [
            jira.myself().pipe(Effect.orElseSucceed(() => null)),
            jira.getTransitions(key).pipe(Effect.orElseSucceed(() => [])),
          ],
          { concurrency: 2 },
        );
        const commentPage = issue.fields.comment;
        const read = (commentPage?.startAt ?? 0) + (commentPage?.comments.length ?? 0);
        return {
          ...toSummary(issue, host),
          body: adfToMarkdown(issue.fields.description),
          viewer: me?.accountId ?? null,
          viewerPermissions: VIEWER_PERMISSIONS,
          states: toStates(issue, transitions),
          comments: (commentPage?.comments ?? []).map((comment) =>
            toComment(comment, host, issue.key),
          ),
          commentsCursor:
            commentPage !== undefined && read < commentPage.total ? String(read) : null,
          events: toEvents(issue.changelog?.histories ?? []),
          linkedPullRequests: [],
        };
      }),

      getComments: Effect.fn("JiraIssueTracker.getComments")(function* (input) {
        const key = input.key.trim().toUpperCase();
        const startAt = Number(input.cursor);
        if (!Number.isSafeInteger(startAt) || startAt < 0) {
          return yield* failed("getComments", "That comment cursor is not valid.");
        }
        const [host, page] = yield* Effect.all(
          [jira.host(), jira.getComments({ key, startAt, maxResults: COMMENTS_PAGE })],
          { concurrency: 2 },
        );
        return {
          comments: page.comments.map((comment) => toComment(comment, host, key)),
          nextCursor: page.nextStartAt === null ? null : String(page.nextStartAt),
        };
      }),

      create: Effect.fn("JiraIssueTracker.create")(function* (input) {
        const project = yield* requireProject("create", input.scope);
        const issueType = (project.issueTypes ?? []).find((type) => type.subtask !== true);
        const preferred =
          (project.issueTypes ?? []).find(
            (type) => type.subtask !== true && type.name.toLowerCase() === PREFERRED_ISSUE_TYPE,
          ) ?? issueType;
        if (preferred === undefined) {
          return yield* failed(
            "create",
            `Jira project ${project.key} offers no issue type to file.`,
          );
        }
        const assigneeId = yield* resolveAssignee("create", project.key, input.assignees);
        const host = yield* jira.host();
        const created = yield* jira.createIssue({
          projectKey: project.key,
          issueTypeId: preferred.id,
          summary: input.title,
          description: markdownToAdf(input.body),
          labels: input.labels,
          assigneeId,
        });
        return { key: created.key, displayKey: created.key, url: issueUrl(host, created.key) };
      }),

      comment: Effect.fn("JiraIssueTracker.comment")(function* (input) {
        const key = yield* requireScopeIssue("comment", input);
        yield* jira.addComment(key, markdownToAdf(input.body));
      }),

      update: Effect.fn("JiraIssueTracker.update")(function* (input) {
        const key = yield* requireScopeIssue("update", input);
        const fields: Record<string, unknown> = {};
        if (input.title !== undefined) fields["summary"] = input.title;
        if (input.body !== undefined) fields["description"] = markdownToAdf(input.body);
        if (input.labels !== undefined) fields["labels"] = input.labels;
        if (input.assignees !== undefined) {
          const assigneeId = yield* resolveAssignee(
            "update",
            input.scope.trim().toUpperCase(),
            input.assignees,
          );
          fields["assignee"] = assigneeId === null ? null : { accountId: assigneeId };
        }
        yield* jira.updateIssue(key, fields);
      }),

      setState: Effect.fn("JiraIssueTracker.setState")(function* (input) {
        const key = yield* requireScopeIssue("setState", input);
        const transitions = yield* jira.getTransitions(key);
        const wanted = transitions.find(
          (transition) => transition.to?.name === input.state || transition.name === input.state,
        );
        if (wanted === undefined) {
          return yield* failed(
            "setState",
            `This issue has no transition to "${input.state}" right now.`,
          );
        }
        yield* jira.doTransition(key, wanted.id);
      }),

      listCandidates: Effect.fn("JiraIssueTracker.listCandidates")(function* (input) {
        const scope = input.scope.trim().toUpperCase();
        const [labels, users] = yield* Effect.all(
          [jira.listLabels(), jira.assignableUsers(scope)],
          { concurrency: 2 },
        );
        return {
          labels: labels.labels.map((name) => ({ name, color: null, description: null })),
          assignees: users.flatMap((user) => {
            const actor = toActor(user);
            return actor === null || user.accountId === undefined
              ? []
              : [{ ...actor, id: user.accountId }];
          }),
          truncated: labels.truncated,
        };
      }),
    };
    return api;
  },
);
