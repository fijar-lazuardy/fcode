/**
 * Jira Cloud's REST v3 API, signed with HTTP Basic (`email:apiToken`) against the site the
 * credential names. The credential is packed into the one connect field and split by
 * `./credential.ts`; every call reads it fresh from Settings so a change applies without a
 * restart. A 429 maps to `rate-limited` with `Retry-After` honoured; 401/403 to `unauthenticated`.
 */
import * as Clock from "effect/Clock";
import * as Context from "effect/Context";
import * as Effect from "effect/Effect";
import * as Layer from "effect/Layer";
import * as Schema from "effect/Schema";
import {
  FetchHttpClient,
  HttpClient,
  HttpClientRequest,
  type HttpClientResponse,
} from "effect/http";
import { IssueTrackerError } from "@t3tools/source-control-core/server/IssueTracker";
import * as IssueTrackerHost from "@t3tools/source-control-core/server/IssueTrackerHost";

import { JIRA_KIND } from "../shared/issueUrl.ts";
import { type AdfNode } from "./adf.ts";
import { CREDENTIAL_FORMAT, type JiraCredential, parseCredential } from "./credential.ts";

export const KIND = JIRA_KIND;

const fail = (
  operation: string,
  reason: IssueTrackerError["reason"],
  detail: string,
  extra: { readonly retryAt?: number; readonly cause?: unknown } = {},
) =>
  new IssueTrackerError({
    tracker: KIND,
    operation,
    reason,
    detail,
    ...(extra.retryAt === undefined ? {} : { retryAt: extra.retryAt }),
    ...(extra.cause === undefined ? {} : { cause: extra.cause }),
  });

// -- Response shapes, kept to what the tracker reads. Everything else on a Jira entity is ignored.

const JiraUser = Schema.Struct({
  accountId: Schema.optional(Schema.String),
  displayName: Schema.optional(Schema.String),
  avatarUrls: Schema.optional(Schema.Struct({ "48x48": Schema.optional(Schema.String) })),
});
export type JiraUser = typeof JiraUser.Type;

const JiraStatus = Schema.Struct({
  name: Schema.String,
  statusCategory: Schema.optional(Schema.Struct({ key: Schema.optional(Schema.String) })),
});

const JiraComment = Schema.Struct({
  id: Schema.String,
  author: Schema.optional(Schema.NullOr(JiraUser)),
  body: Schema.optional(Schema.Unknown),
  created: Schema.String,
  updated: Schema.optional(Schema.String),
});
export type JiraComment = typeof JiraComment.Type;

const JiraCommentPage = Schema.Struct({
  comments: Schema.Array(JiraComment),
  startAt: Schema.Number,
  maxResults: Schema.Number,
  total: Schema.Number,
});

const JiraChangeItem = Schema.Struct({
  field: Schema.String,
  fieldtype: Schema.optional(Schema.String),
  fromString: Schema.optional(Schema.NullOr(Schema.String)),
  toString: Schema.optional(Schema.NullOr(Schema.String)),
});

const JiraHistory = Schema.Struct({
  id: Schema.String,
  author: Schema.optional(Schema.NullOr(JiraUser)),
  created: Schema.String,
  items: Schema.Array(JiraChangeItem),
});
export type JiraHistory = typeof JiraHistory.Type;

const JiraFields = Schema.Struct({
  summary: Schema.optional(Schema.NullOr(Schema.String)),
  status: Schema.optional(JiraStatus),
  created: Schema.optional(Schema.String),
  updated: Schema.optional(Schema.String),
  resolutiondate: Schema.optional(Schema.NullOr(Schema.String)),
  creator: Schema.optional(Schema.NullOr(JiraUser)),
  reporter: Schema.optional(Schema.NullOr(JiraUser)),
  assignee: Schema.optional(Schema.NullOr(JiraUser)),
  labels: Schema.optional(Schema.Array(Schema.String)),
  description: Schema.optional(Schema.Unknown),
  comment: Schema.optional(JiraCommentPage),
});

const JiraIssue = Schema.Struct({
  key: Schema.String,
  fields: JiraFields,
  changelog: Schema.optional(Schema.Struct({ histories: Schema.Array(JiraHistory) })),
});
export type JiraIssue = typeof JiraIssue.Type;

const JiraSearchResult = Schema.Struct({
  issues: Schema.optional(Schema.Array(JiraIssue)),
  nextPageToken: Schema.optional(Schema.NullOr(Schema.String)),
  isLast: Schema.optional(Schema.Boolean),
});

const JiraTransition = Schema.Struct({
  id: Schema.String,
  name: Schema.String,
  to: Schema.optional(
    Schema.Struct({
      name: Schema.optional(Schema.String),
      statusCategory: Schema.optional(Schema.Struct({ key: Schema.optional(Schema.String) })),
    }),
  ),
});
export type JiraTransition = typeof JiraTransition.Type;

const JiraIssueType = Schema.Struct({
  id: Schema.String,
  name: Schema.String,
  subtask: Schema.optional(Schema.Boolean),
});

const JiraProject = Schema.Struct({
  id: Schema.String,
  key: Schema.String,
  name: Schema.String,
  issueTypes: Schema.optional(Schema.Array(JiraIssueType)),
});
export type JiraProject = typeof JiraProject.Type;

const JiraProjectPage = Schema.Struct({
  values: Schema.Array(Schema.Struct({ key: Schema.String, name: Schema.String })),
});

const JiraLabelPage = Schema.Struct({
  values: Schema.Array(Schema.String),
  isLast: Schema.optional(Schema.Boolean),
  total: Schema.optional(Schema.Number),
});

const JiraCreated = Schema.Struct({ key: Schema.String });

export interface JiraViewer {
  readonly accountId: string;
  readonly displayName: string;
}

export interface JiraApiService {
  /** The account a credential signs in as and the projects it can read. Vets a credential to connect. */
  readonly probe: (packed: string) => Effect.Effect<
    {
      readonly viewer: JiraViewer;
      readonly host: string;
      readonly scopes: ReadonlyArray<{ readonly key: string; readonly name: string }>;
    },
    IssueTrackerError
  >;
  readonly myself: () => Effect.Effect<JiraViewer, IssueTrackerError>;
  readonly host: () => Effect.Effect<string, IssueTrackerError>;
  readonly search: (input: {
    readonly jql: string;
    readonly fields: ReadonlyArray<string>;
    readonly maxResults: number;
    readonly nextPageToken?: string | undefined;
  }) => Effect.Effect<
    { readonly issues: ReadonlyArray<JiraIssue>; readonly nextPageToken: string | null },
    IssueTrackerError
  >;
  /** Null when the site has no issue by that key, or the credential cannot see it. */
  readonly getIssue: (
    key: string,
    commentsPerPage: number,
  ) => Effect.Effect<JiraIssue | null, IssueTrackerError>;
  readonly getComments: (input: {
    readonly key: string;
    readonly startAt: number;
    readonly maxResults: number;
  }) => Effect.Effect<
    { readonly comments: ReadonlyArray<JiraComment>; readonly nextStartAt: number | null },
    IssueTrackerError
  >;
  readonly getProject: (key: string) => Effect.Effect<JiraProject | null, IssueTrackerError>;
  readonly createIssue: (input: {
    readonly projectKey: string;
    readonly issueTypeId: string;
    readonly summary: string;
    readonly description: AdfNode;
    readonly labels: ReadonlyArray<string>;
    readonly assigneeId: string | null;
  }) => Effect.Effect<{ readonly key: string }, IssueTrackerError>;
  readonly updateIssue: (
    key: string,
    fields: Record<string, unknown>,
  ) => Effect.Effect<void, IssueTrackerError>;
  readonly addComment: (key: string, body: AdfNode) => Effect.Effect<void, IssueTrackerError>;
  readonly getTransitions: (
    key: string,
  ) => Effect.Effect<ReadonlyArray<JiraTransition>, IssueTrackerError>;
  readonly doTransition: (
    key: string,
    transitionId: string,
  ) => Effect.Effect<void, IssueTrackerError>;
  readonly listLabels: () => Effect.Effect<
    { readonly labels: ReadonlyArray<string>; readonly truncated: boolean },
    IssueTrackerError
  >;
  readonly assignableUsers: (
    projectKey: string,
  ) => Effect.Effect<ReadonlyArray<JiraUser>, IssueTrackerError>;
}

export class JiraApi extends Context.Service<JiraApi, JiraApiService>()(
  "@t3tools/issue-tracker-jira/server/JiraApi",
) {}

/** How long after `now` a `Retry-After` header asks the caller to wait, as an absolute ms time. */
function retryAtFromHeader(value: string | undefined, now: number): number | undefined {
  const seconds = /^\d+$/u.test(value?.trim() ?? "") ? Number(value) : Number.NaN;
  return Number.isSafeInteger(seconds) ? now + seconds * 1000 : undefined;
}

export const make = Effect.gen(function* () {
  const httpClient = yield* HttpClient.HttpClient;
  const trackerHost = yield* IssueTrackerHost.IssueTrackerHost;

  const storedCredential = (operation: string) =>
    trackerHost.credentials.get(KIND).pipe(
      Effect.flatMap(
        Effect.fromOption(() =>
          fail(operation, "unauthenticated", "Jira is not connected on this server."),
        ),
      ),
      Effect.flatMap((packed) => {
        const credential = parseCredential(packed);
        return credential === null
          ? Effect.fail(
              fail(
                operation,
                "unauthenticated",
                `The saved Jira credential is not in the expected form: ${CREDENTIAL_FORMAT}.`,
              ),
            )
          : Effect.succeed(credential);
      }),
    );

  /** Sends one authenticated request and decodes a 2xx JSON body; a 404 becomes `not-found`. */
  const send = Effect.fn("JiraApi.send")(function* <S extends Schema.Top>(
    operation: string,
    credential: JiraCredential,
    build: (base: string) => HttpClientRequest.HttpClientRequest,
    schema: S,
  ) {
    const request = build(`${credential.baseUrl}/rest/api/3`).pipe(
      HttpClientRequest.basicAuth(credential.email, credential.apiToken),
      HttpClientRequest.setHeaders({ accept: "application/json" }),
    );
    const response: HttpClientResponse.HttpClientResponse = yield* httpClient.execute(request).pipe(
      Effect.provideService(FetchHttpClient.RequestInit, { redirect: "error" }),
      Effect.provideService(HttpClient.TracerPropagationEnabled, false),
      Effect.mapError((cause) =>
        fail(operation, "failed", "Jira could not be reached. Check the site and connection.", {
          cause,
        }),
      ),
    );
    if (response.status < 200 || response.status >= 300) {
      return yield* toStatusError(operation, response);
    }
    const body = yield* response.json.pipe(Effect.orElseSucceed((): unknown => null));
    return yield* Schema.decodeUnknownEffect(schema)(body).pipe(
      Effect.mapError((cause) =>
        fail(operation, "failed", "Jira returned a reply T3 Code couldn't read.", { cause }),
      ),
    );
  });

  const toStatusError = Effect.fn("JiraApi.toStatusError")(function* (
    operation: string,
    response: HttpClientResponse.HttpClientResponse,
  ) {
    const body = yield* response.json.pipe(Effect.orElseSucceed((): unknown => null));
    const message = jiraMessage(body);
    const now = yield* Clock.currentTimeMillis;
    if (response.status === 429) {
      const retryAt = retryAtFromHeader(response.headers["retry-after"], now);
      return yield* fail(
        operation,
        "rate-limited",
        "Jira's rate limit was reached.",
        retryAt === undefined ? {} : { retryAt },
      );
    }
    if (response.status === 401 || response.status === 403) {
      return yield* fail(operation, "unauthenticated", "Jira rejected the credential.");
    }
    if (response.status === 404) {
      return yield* fail(operation, "not-found", "Jira has no such issue, or it is not visible.");
    }
    return yield* fail(operation, "failed", message ?? `Jira returned HTTP ${response.status}.`);
  });

  const call = <S extends Schema.Top>(
    operation: string,
    build: (base: string) => HttpClientRequest.HttpClientRequest,
    schema: S,
  ) =>
    storedCredential(operation).pipe(
      Effect.flatMap((credential) => send(operation, credential, build, schema)),
    );

  const jsonBody = (request: HttpClientRequest.HttpClientRequest, value: unknown) =>
    request.pipe(HttpClientRequest.bodyJsonUnsafe(value));

  const probe: JiraApiService["probe"] = (packed) => {
    const credential = parseCredential(packed);
    if (credential === null) {
      return Effect.fail(
        fail("probe", "unauthenticated", `That isn't in the expected form: ${CREDENTIAL_FORMAT}.`),
      );
    }
    return Effect.all(
      [
        send("probe", credential, (base) => HttpClientRequest.get(`${base}/myself`), JiraUser),
        send(
          "probe",
          credential,
          (base) =>
            HttpClientRequest.get(`${base}/project/search`).pipe(
              HttpClientRequest.setUrlParams({ maxResults: "50", orderBy: "name" }),
            ),
          JiraProjectPage,
        ),
      ],
      { concurrency: 2 },
    ).pipe(
      Effect.map(([user, projects]) => ({
        viewer: toViewer(user),
        host: credential.host,
        scopes: projects.values.map((project) => ({ key: project.key, name: project.name })),
      })),
    );
  };

  const myself: JiraApiService["myself"] = () =>
    call("myself", (base) => HttpClientRequest.get(`${base}/myself`), JiraUser).pipe(
      Effect.map(toViewer),
    );

  const host: JiraApiService["host"] = () =>
    storedCredential("host").pipe(Effect.map((credential) => credential.host));

  const search: JiraApiService["search"] = (input) =>
    call(
      "search",
      (base) =>
        jsonBody(HttpClientRequest.post(`${base}/search/jql`), {
          jql: input.jql,
          fields: input.fields,
          maxResults: input.maxResults,
          ...(input.nextPageToken === undefined ? {} : { nextPageToken: input.nextPageToken }),
        }),
      JiraSearchResult,
    ).pipe(
      Effect.map((result) => ({
        issues: result.issues ?? [],
        nextPageToken: result.isLast === true ? null : (result.nextPageToken ?? null),
      })),
    );

  const getIssue: JiraApiService["getIssue"] = (key, commentsPerPage) =>
    call(
      "getIssue",
      (base) =>
        HttpClientRequest.get(`${base}/issue/${encodeURIComponent(key)}`).pipe(
          HttpClientRequest.setUrlParams({
            expand: "changelog",
            fields: "*navigable,comment,description",
            maxResults: String(commentsPerPage),
          }),
        ),
      JiraIssue,
    ).pipe(
      Effect.map((issue): JiraIssue | null => issue),
      Effect.catchIf(
        (error) => error.reason === "not-found",
        () => Effect.succeed(null),
      ),
    );

  const getComments: JiraApiService["getComments"] = (input) =>
    call(
      "getComments",
      (base) =>
        HttpClientRequest.get(`${base}/issue/${encodeURIComponent(input.key)}/comment`).pipe(
          HttpClientRequest.setUrlParams({
            startAt: String(input.startAt),
            maxResults: String(input.maxResults),
            orderBy: "created",
          }),
        ),
      JiraCommentPage,
    ).pipe(
      Effect.map((page) => {
        const read = page.startAt + page.comments.length;
        return { comments: page.comments, nextStartAt: read < page.total ? read : null };
      }),
    );

  const getProject: JiraApiService["getProject"] = (key) =>
    call(
      "getProject",
      (base) =>
        HttpClientRequest.get(`${base}/project/${encodeURIComponent(key)}`).pipe(
          HttpClientRequest.setUrlParams({ expand: "issueTypes" }),
        ),
      JiraProject,
    ).pipe(
      Effect.map((project): JiraProject | null => project),
      Effect.catchIf(
        (error) => error.reason === "not-found",
        () => Effect.succeed(null),
      ),
    );

  const createIssue: JiraApiService["createIssue"] = (input) =>
    call(
      "createIssue",
      (base) =>
        jsonBody(HttpClientRequest.post(`${base}/issue`), {
          fields: {
            project: { key: input.projectKey },
            issuetype: { id: input.issueTypeId },
            summary: input.summary,
            description: input.description,
            labels: input.labels,
            ...(input.assigneeId === null ? {} : { assignee: { accountId: input.assigneeId } }),
          },
        }),
      JiraCreated,
    );

  const updateIssue: JiraApiService["updateIssue"] = (key, fields) =>
    call(
      "updateIssue",
      (base) =>
        jsonBody(HttpClientRequest.put(`${base}/issue/${encodeURIComponent(key)}`), { fields }),
      Schema.Unknown,
    ).pipe(Effect.asVoid);

  const addComment: JiraApiService["addComment"] = (key, body) =>
    call(
      "addComment",
      (base) =>
        jsonBody(HttpClientRequest.post(`${base}/issue/${encodeURIComponent(key)}/comment`), {
          body,
        }),
      Schema.Unknown,
    ).pipe(Effect.asVoid);

  const getTransitions: JiraApiService["getTransitions"] = (key) =>
    call(
      "getTransitions",
      (base) => HttpClientRequest.get(`${base}/issue/${encodeURIComponent(key)}/transitions`),
      Schema.Struct({ transitions: Schema.Array(JiraTransition) }),
    ).pipe(Effect.map((result) => result.transitions));

  const doTransition: JiraApiService["doTransition"] = (key, transitionId) =>
    call(
      "doTransition",
      (base) =>
        jsonBody(HttpClientRequest.post(`${base}/issue/${encodeURIComponent(key)}/transitions`), {
          transition: { id: transitionId },
        }),
      Schema.Unknown,
    ).pipe(Effect.asVoid);

  const listLabels: JiraApiService["listLabels"] = () =>
    call(
      "listLabels",
      (base) =>
        HttpClientRequest.get(`${base}/label`).pipe(
          HttpClientRequest.setUrlParams({ maxResults: "200" }),
        ),
      JiraLabelPage,
    ).pipe(Effect.map((page) => ({ labels: page.values, truncated: page.isLast === false })));

  const assignableUsers: JiraApiService["assignableUsers"] = (projectKey) =>
    call(
      "assignableUsers",
      (base) =>
        HttpClientRequest.get(`${base}/user/assignable/search`).pipe(
          HttpClientRequest.setUrlParams({ project: projectKey, maxResults: "200" }),
        ),
      Schema.Array(JiraUser),
    );

  return JiraApi.of({
    probe,
    myself,
    host,
    search,
    getIssue,
    getComments,
    getProject,
    createIssue,
    updateIssue,
    addComment,
    getTransitions,
    doTransition,
    listLabels,
    assignableUsers,
  });
});

function toViewer(user: JiraUser): JiraViewer {
  return {
    accountId: user.accountId ?? "",
    displayName: user.displayName ?? user.accountId ?? "Jira user",
  };
}

/** Jira's error bodies are `{ errorMessages: [...] }` or `{ errors: { field: msg } }`. */
function jiraMessage(body: unknown): string | undefined {
  if (body === null || typeof body !== "object") return undefined;
  const record = body as { errorMessages?: unknown; errors?: unknown };
  if (Array.isArray(record.errorMessages) && typeof record.errorMessages[0] === "string") {
    return record.errorMessages[0];
  }
  if (record.errors !== null && typeof record.errors === "object") {
    const first = Object.values(record.errors as Record<string, unknown>).find(
      (value) => typeof value === "string",
    );
    if (typeof first === "string") return first;
  }
  return undefined;
}

export const layer = Layer.effect(JiraApi, make);
