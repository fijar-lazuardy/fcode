import { describe, expect, it } from "@effect/vitest";

import { parseCredential } from "./credential.ts";

describe("parseCredential", () => {
  it("splits a packed site, email and token, normalising the site to an origin", () => {
    expect(parseCredential("acme.atlassian.net | me@acme.com | tok_123")).toEqual({
      baseUrl: "https://acme.atlassian.net",
      host: "acme.atlassian.net",
      email: "me@acme.com",
      apiToken: "tok_123",
    });
    // A full origin with a trailing slash is accepted too.
    expect(parseCredential("https://acme.atlassian.net/ | me@acme.com | tok_123")).toMatchObject({
      baseUrl: "https://acme.atlassian.net",
    });
  });

  it("rejects malformed credentials", () => {
    for (const packed of [
      "acme.atlassian.net | me@acme.com", // too few parts
      "acme.atlassian.net | me@acme.com | tok | extra", // too many
      "acme.example.com | me@acme.com | tok", // not an atlassian.net site
      "acme.atlassian.net/jira | me@acme.com | tok", // site carries a path
      "acme.atlassian.net | not-an-email | tok", // bad email
      "acme.atlassian.net | me@acme.com | ", // empty token
    ]) {
      expect(parseCredential(packed), packed).toBeNull();
    }
  });
});
