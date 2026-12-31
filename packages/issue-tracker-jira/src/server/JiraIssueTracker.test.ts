import { describe, expect, it } from "@effect/vitest";
import * as Effect from "effect/Effect";
import * as Layer from "effect/Layer";
import * as Option from "effect/Option";
import { HttpClient, HttpClientResponse } from "effect/http";
import { IssueTrackerKind } from "@t3tools/contracts";
import type { StandaloneIssueTrackerApi } from "@t3tools/source-control-core/server/IssueTracker";
import * as IssueTrackerHost from "@t3tools/source-control-core/server/IssueTrackerHost";

import * as JiraApi from "./JiraApi.ts";
import * as JiraIssueTracker from "./JiraIssueTracker.ts";

const PACKED = "acme.atlassian.net | me@acme.test | tok_123";

interface Captured {
  readonly method: string;
  readonly path: string;
  readonly search: string;
  readonly authorization: string | undefined;
  readonly body: unknown;
}

type Handler = (input: { readonly body: unknown; readonly url: URL }) => unknown;

const user = (accountId: string, displayName: string) => ({
  accountId,
  displayName,
  avatarUrls: { "48x48": `https://acme.atlassian.net/avatar/${accountId}` },
});
const JULIUS = user("acc_julius", "Julius");
const THEO = user("acc_theo", "Theo");

const status = (name: string, categoryKey: string) => ({
  name,
  statusCategory: { key: categoryKey },
});

function fakeJira(routes: Record<string, Handler>, stored: string | null = PACKED) {
  const requests: Captured[] = [];
  const http = Layer.succeed(
    HttpClient.HttpClient,
    HttpClient.make((request) =>
      Effect.sync(() => {
        const url = new URL(request.url);
        const path = url.pathname.replace("/rest/api/3", "");
        const raw = request.body;
        const text = raw._tag === "Uint8Array" ? new TextDecoder().decode(raw.body) : "";
        const body = text.length > 0 ? (JSON.parse(text) as unknown) : undefined;
        requests.push({
          method: request.method,
          path,
          search: url.search,
          authorization: request.headers.authorization,
          body,
        });
        const handler = routes[`${request.method} ${path}`];
        const answered = handler?.({ body, url });
        const response =
          answered instanceof Response
            ? answered
            : handler === undefined
              ? new Response(
                  JSON.stringify({ errorMessages: [`No route for ${request.method} ${path}`] }),
                  { status: 404, headers: { "content-type": "application/json" } },
                )
              : new Response(JSON.stringify(answered ?? {}), {
                  status: 200,
                  headers: { "content-type": "application/json" },
                });
        return HttpClientResponse.fromWeb(request, response);
      }),
    ),
  );
  const host = Layer.succeed(
    IssueTrackerHost.IssueTrackerHost,
    IssueTrackerHost.IssueTrackerHost.of({
      credentials: { get: () => Effect.succeed(Option.fromNullishOr(stored)) },
    }),
  );
  const tracker = JiraIssueTracker.make.pipe(
    Effect.map((api) => api as Required<StandaloneIssueTrackerApi>),
    Effect.provide(JiraApi.layer.pipe(Layer.provide(Layer.merge(http, host)))),
  );
  return { tracker, requests };
}

const paragraph = (text: string) => ({
  type: "doc",
  version: 1,
  content: [{ type: "paragraph", content: [{ type: "text", text }] }],
});

const target = { cwd: "/w/web", host: "acme.atlassian.net", scope: "ENG" };

describe("JiraIssueTracker", () => {
  it.effect("connects a packed credential and reports its account and projects", () =>
    Effect.gen(function* () {
      const { tracker, requests } = fakeJira({
        "GET /myself": () => JULIUS,
        "GET /project/search": () => ({
          values: [
            { key: "ENG", name: "Engineering" },
            { key: "OPS", name: "Operations" },
          ],
        }),
      });
      const api = yield* tracker;
      expect(api.kind).toBe(IssueTrackerKind.make("jira"));
      expect(api.standalone).toMatchObject({ host: "atlassian.net", scopeNoun: "project" });

      const probed = yield* api.probeCredential(PACKED);
      expect(probed).toEqual({
        account: "Julius",
        workspace: "acme.atlassian.net",
        scopes: [
          { key: "ENG", name: "Engineering" },
          { key: "OPS", name: "Operations" },
        ],
      });
      expect(yield* api.getViewer(target)).toBe("acc_julius");
      // HTTP Basic, built from the packed email and token.
      const expected = `Basic ${Buffer.from("me@acme.test:tok_123").toString("base64")}`;
      expect(requests.every((r) => r.authorization === expected)).toBe(true);
    }),
  );

  it.effect("builds JQL from the filters and maps issues to summaries", () =>
    Effect.gen(function* () {
      let jql = "";
      const { tracker } = fakeJira({
        "POST /search/jql": ({ body }) => {
          jql = (body as { jql: string }).jql;
          return {
            isLast: false,
            nextPageToken: "tok_next",
            issues: [
              {
                key: "ENG-2",
                fields: {
                  summary: "Done one",
                  status: status("Done", "done"),
                  created: "2026-07-01T00:00:00.000+0000",
                  updated: "2026-07-02T00:00:00.000+0000",
                  resolutiondate: "2026-07-03T00:00:00.000+0000",
                  reporter: JULIUS,
                  assignee: THEO,
                  labels: ["bug"],
                },
              },
              {
                key: "ENG-1",
                fields: {
                  summary: "Open one",
                  status: status("In Progress", "indeterminate"),
                  created: "2026-07-01T00:00:00.000+0000",
                  updated: "2026-07-01T06:00:00.000+0000",
                  resolutiondate: null,
                  reporter: JULIUS,
                  assignee: null,
                  labels: [],
                },
              },
            ],
          };
        },
      });
      const api = yield* tracker;
      const page = yield* api.listIssues({
        ...target,
        state: "open",
        involvement: "assigned",
        viewer: "acc_julius",
        labels: ["Bug"],
        assignee: "acc_theo",
        query: "42",
        sort: "updated",
        limit: 50,
      });
      expect(jql).toBe(
        'project = "ENG" AND statusCategory != Done AND assignee = "acc_julius"' +
          ' AND assignee = "acc_theo" AND labels = "Bug"' +
          ' AND (summary ~ "42*" OR text ~ "42*" OR key = "ENG-42") ORDER BY updated DESC',
      );
      expect(page.nextCursor).toBe("tok_next");
      expect(page.items.map((item) => [item.key, item.state])).toEqual([
        ["ENG-2", { category: "closed", name: "Done", closeReason: "done" }],
        ["ENG-1", { category: "open", name: "In Progress" }],
      ]);
      expect(page.items[0]).toMatchObject({
        url: "https://acme.atlassian.net/browse/ENG-2",
        author: { login: "acc_julius", name: "Julius" },
        assignees: [{ login: "acc_theo", name: "Theo" }],
        labels: [{ name: "bug", color: null }],
        closedAt: "2026-07-03T00:00:00.000Z",
      });
    }),
  );

  it.effect("reads an issue with its body, comments, events and workflow states", () =>
    Effect.gen(function* () {
      const { tracker } = fakeJira({
        "GET /myself": () => JULIUS,
        "GET /issue/ENG-7": () => ({
          key: "ENG-7",
          fields: {
            summary: "A bug",
            status: status("In Progress", "indeterminate"),
            created: "2026-07-01T00:00:00.000+0000",
            updated: "2026-07-02T00:00:00.000+0000",
            resolutiondate: null,
            reporter: JULIUS,
            assignee: THEO,
            labels: ["bug"],
            description: paragraph("the description"),
            comment: {
              startAt: 0,
              maxResults: 50,
              total: 2,
              comments: [
                {
                  id: "10001",
                  author: THEO,
                  body: paragraph("first comment"),
                  created: "2026-07-01T01:00:00.000+0000",
                },
              ],
            },
          },
          changelog: {
            histories: [
              {
                id: "h1",
                author: JULIUS,
                created: "2026-07-01T02:00:00.000+0000",
                items: [
                  { field: "status", toString: "In Progress", fromString: "To Do" },
                  { field: "assignee", toString: "Theo", fromString: null },
                  { field: "summary", toString: "A bug", fromString: "a bug" },
                  { field: "priority", toString: "High", fromString: "Low" },
                ],
              },
            ],
          },
        }),
        "GET /issue/ENG-7/transitions": () => ({
          transitions: [
            {
              id: "21",
              name: "Start",
              to: { name: "In Progress", statusCategory: { key: "indeterminate" } },
            },
            { id: "31", name: "Finish", to: { name: "Done", statusCategory: { key: "done" } } },
          ],
        }),
      });
      const api = yield* tracker;
      const detail = yield* api.getIssue({ ...target, key: "eng-7" });
      expect(detail.viewer).toBe("acc_julius");
      expect(detail.body).toBe("the description");
      expect(detail.commentsCursor).toBe("1");
      expect(detail.comments).toEqual([
        {
          id: "10001",
          author: { login: "acc_theo", name: "Theo", avatarUrl: THEO.avatarUrls["48x48"] },
          body: "first comment",
          createdAt: "2026-07-01T01:00:00.000Z",
          url: "https://acme.atlassian.net/browse/ENG-7?focusedCommentId=10001",
        },
      ]);
      // Unknown changelog fields (priority) are dropped; the rest map to the shared vocabulary.
      expect(detail.events.map((event) => [event.kind, event.detail])).toEqual([
        ["state-changed", "In Progress"],
        ["assigned", "Theo"],
        ["renamed", "A bug"],
      ]);
      expect(detail.states).toEqual([
        { category: "open", name: "In Progress" },
        { category: "closed", name: "Done", closeReason: "done" },
      ]);
      expect(detail.linkedPullRequests).toEqual([]);

      const missing = yield* Effect.flip(api.getIssue({ ...target, key: "ENG-404" }));
      expect(missing.reason).toBe("not-found");
    }),
  );

  it.effect("moves an issue through a transition named by its target state", () =>
    Effect.gen(function* () {
      const transitioned: unknown[] = [];
      const { tracker, requests } = fakeJira({
        "GET /issue/ENG-1/transitions": () => ({
          transitions: [
            { id: "31", name: "Finish", to: { name: "Done", statusCategory: { key: "done" } } },
          ],
        }),
        "POST /issue/ENG-1/transitions": ({ body }) => {
          transitioned.push(body);
          return new Response(null, { status: 204 });
        },
      });
      const api = yield* tracker;

      // A key outside the bound project is refused before any request is made.
      const foreign = yield* Effect.flip(api.setState({ ...target, key: "OPS-3", state: "Done" }));
      expect(foreign.detail).toContain("OPS");
      expect(requests).toHaveLength(0);

      yield* api.setState({ ...target, key: "ENG-1", state: "Done" });
      expect(transitioned).toEqual([{ transition: { id: "31" } }]);

      const unknown = yield* Effect.flip(
        api.setState({ ...target, key: "ENG-1", state: "Archived" }),
      );
      expect(unknown.detail).toContain("Archived");
    }),
  );

  it.effect("creates an issue with the project's Task type and an ADF description", () =>
    Effect.gen(function* () {
      let created: unknown;
      const { tracker } = fakeJira({
        "GET /project/ENG": () => ({
          id: "p_eng",
          key: "ENG",
          name: "Engineering",
          issueTypes: [
            { id: "t_sub", name: "Subtask", subtask: true },
            { id: "t_story", name: "Story", subtask: false },
            { id: "t_task", name: "Task", subtask: false },
          ],
        }),
        "GET /user/assignable/search": () => [THEO],
        "POST /issue": ({ body }) => {
          created = body;
          return { key: "ENG-9" };
        },
      });
      const api = yield* tracker;
      const result = yield* api.create({
        ...target,
        title: "New thing",
        body: "do the thing",
        labels: ["bug"],
        assignees: ["acc_theo"],
      });
      expect(result).toEqual({
        key: "ENG-9",
        displayKey: "ENG-9",
        url: "https://acme.atlassian.net/browse/ENG-9",
      });
      expect(created).toEqual({
        fields: {
          project: { key: "ENG" },
          issuetype: { id: "t_task" },
          summary: "New thing",
          description: paragraph("do the thing"),
          labels: ["bug"],
          assignee: { accountId: "acc_theo" },
        },
      });
    }),
  );

  it.effect("parses Jira issue links and reports a rate limit", () =>
    Effect.gen(function* () {
      const { tracker } = fakeJira({
        "POST /search/jql": () =>
          new Response(JSON.stringify({ errorMessages: ["Rate limit"] }), {
            status: 429,
            headers: { "content-type": "application/json", "retry-after": "30" },
          }),
      });
      const api = yield* tracker;
      expect(api.parseIssueUrl(new URL("https://acme.atlassian.net/browse/ENG-1"))).toEqual({
        host: "acme.atlassian.net",
        workspace: "acme.atlassian.net",
        scope: "ENG",
        key: "ENG-1",
      });
      expect(api.parseIssueUrl(new URL("https://acme.example.com/browse/ENG-1"))).toBeNull();

      const refused = yield* Effect.flip(
        api.listIssues({ ...target, state: "all", involvement: "all", sort: "updated", limit: 50 }),
      );
      expect(refused.reason).toBe("rate-limited");
      expect(typeof refused.retryAt).toBe("number");
    }),
  );

  it.effect("refuses writes when no credential is connected", () =>
    Effect.gen(function* () {
      const { tracker } = fakeJira({}, null);
      const api = yield* tracker;
      const error = yield* Effect.flip(api.getViewer(target));
      expect(error.reason).toBe("unauthenticated");
    }),
  );
});
