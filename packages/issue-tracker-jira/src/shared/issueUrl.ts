import { IssueTrackerKind } from "@t3tools/contracts";

export const JIRA_KIND = IssueTrackerKind.make("jira");

/** An issue key: a project key (`ENG`, `ABC2`) and a number, as Jira writes them. */
const ISSUE_KEY = /^([A-Z][A-Z0-9]+)-([1-9][0-9]*)$/;

/** The project key half of an issue key, upper-cased, or null when the key is not one. */
export function parseProjectKey(key: string): string | null {
  return ISSUE_KEY.exec(key.trim().toUpperCase())?.[1] ?? null;
}

/**
 * `https://<site>.atlassian.net/browse/<KEY>-<n>`, keeping the site host so repeated keys across
 * sites stay apart. Jira also links `/jira/software/projects/<KEY>/issues/<KEY>-<n>`; both resolve.
 */
export function parseJiraIssueUrl(url: URL) {
  if (url.protocol !== "https:" || !/\.atlassian\.net$/u.test(url.host.toLowerCase())) return null;
  const host = url.host.toLowerCase();
  const segments = url.pathname.split("/").filter((segment) => segment.length > 0);
  const browse = segments[0] === "browse" ? segments[1] : null;
  const nested = segments.at(-2) === "issues" ? segments.at(-1) : null;
  const key = (browse ?? nested ?? "").toUpperCase();
  const scope = parseProjectKey(key);
  return scope === null ? null : { host, workspace: host, scope, key };
}
