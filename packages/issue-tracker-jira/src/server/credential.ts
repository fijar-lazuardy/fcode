/**
 * Jira Cloud needs three values to authenticate — the site, the account email, and an API token —
 * but the connect flow offers one field. The user pastes all three separated by `|`, and this
 * splits them back out. A later version may give the connect flow real fields; until then the
 * driver is the only thing that knows the packing, so it lives here beside both readers of it.
 */

export interface JiraCredential {
  /** The site's origin, e.g. `https://acme.atlassian.net`, with no trailing slash. */
  readonly baseUrl: string;
  /** What `IssueRef.host` carries for this site's issues: its bare host. */
  readonly host: string;
  readonly email: string;
  readonly apiToken: string;
}

/** What to type in the connect field, shown back when a part is missing. */
export const CREDENTIAL_FORMAT = "site · email · API token (one line, separated by |)";

function normalizeSite(raw: string): { baseUrl: string; host: string } | null {
  const trimmed = raw.trim().replace(/\/+$/u, "");
  if (trimmed.length === 0) return null;
  // Accept a bare host (`acme.atlassian.net`) or a full origin; reject anything with a path.
  let url: URL;
  try {
    url = new URL(/^https?:\/\//u.test(trimmed) ? trimmed : `https://${trimmed}`);
  } catch {
    return null;
  }
  if (url.pathname !== "/" || url.search !== "" || url.hash !== "") return null;
  const host = url.host.toLowerCase();
  if (!/\.atlassian\.net$/u.test(host)) return null;
  return { baseUrl: `https://${host}`, host };
}

/** Splits a packed credential, or null when it is not three non-empty, well-formed parts. */
export function parseCredential(packed: string): JiraCredential | null {
  const parts = packed.split("|").map((part) => part.trim());
  if (parts.length !== 3) return null;
  const [site, email, apiToken] = parts;
  const resolved = normalizeSite(site ?? "");
  if (resolved === null) return null;
  // A plausible email and a non-empty token; Jira is the final judge of both.
  if (email === undefined || !/^[^\s@]+@[^\s@]+\.[^\s@]+$/u.test(email)) return null;
  if (apiToken === undefined || apiToken.length === 0) return null;
  return { baseUrl: resolved.baseUrl, host: resolved.host, email, apiToken };
}
