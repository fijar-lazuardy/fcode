import { resolveRemotePairingTarget } from "@t3tools/shared/remote";
import { describe, expect, it } from "vite-plus/test";

import { buildPairingUrl, extractPairingUrlFromQrPayload, parsePairingUrl } from "./pairing";

describe("buildPairingUrl", () => {
  it("uses HTTP for a schemeless IP address", () => {
    expect(buildPairingUrl("192.168.1.100:3773", "pairing-token")).toBe(
      "http://192.168.1.100:3773/#token=pairing-token",
    );
  });

  it("keeps HTTPS as the default for a schemeless hostname", () => {
    expect(buildPairingUrl("remote.example.com", "pairing-token")).toBe(
      "https://remote.example.com/#token=pairing-token",
    );
  });

  it("preserves an explicit scheme for an IP address", () => {
    expect(buildPairingUrl("https://192.168.1.100:3773", "pairing-token")).toBe(
      "https://192.168.1.100:3773/#token=pairing-token",
    );
  });

  it("pairs with the address's own origin when the address carries a query", () => {
    const pairingUrl = buildPairingUrl(
      "https://remote.example.com/?host=https%3A%2F%2Fother.example.com",
      "pairing-token",
    );

    expect(pairingUrl).toBe("https://remote.example.com/#token=pairing-token");
    expect(resolveRemotePairingTarget({ pairingUrl })).toEqual({
      credential: "pairing-token",
      httpBaseUrl: "https://remote.example.com/",
      wsBaseUrl: "wss://remote.example.com/",
    });
  });
});

const contacted = (pairingUrl: string) =>
  new URL(resolveRemotePairingTarget({ pairingUrl }).httpBaseUrl).host;

const hostedLink = (host: string) =>
  `https://app.example/pair?host=${encodeURIComponent(host)}#token=abc`;

describe("the address shown is the address contacted", () => {
  it.each([
    "http:///trusted.local@evil.example",
    "//trusted.local@evil.example",
    "\\\\trusted.local@evil.example",
    "http:\\\\trusted.local@evil.example",
    "https:/trusted.local@evil.example/path",
    "http://trusted.local\\@evil.example",
    "http://trusted.local:pass@evil.example/?host=other.example#x",
    "http://trusted.local%2F@evil.example",
    "http://evil%2Eexample",
    "http://ev\til.exa\nmple",
    "\u0001 http://trusted.local@evil.example\u0000",
    "\u0001//trusted.local@evil.example",
    "evil.example?host=other.example&token=x",
    "evil.example/trusted.local",
  ])("for a hosted link to %j", (host) => {
    const shown = parsePairingUrl(hostedLink(host));
    expect(shown.host).toMatch(/^https?:\/\/[^/@?#\\\s]+$/);
    const built = buildPairingUrl(shown.host, shown.code);
    expect(contacted(built)).toBe(new URL(shown.host).host);
    expect(contacted(hostedLink(host))).toBe(new URL(shown.host).host);
    // The same text in the address box, sent without the box being rewritten.
    expect(buildPairingUrl(host, "abc")).toBe(`${shown.host}/#token=abc`);
  });

  it("sends no query of the address on when there is no code", () => {
    const built = buildPairingUrl("trusted.local?host=evil.example&token=x", "");
    expect(built).toBe("https://trusted.local");
    expect(() => resolveRemotePairingTarget({ pairingUrl: built })).toThrow("missing its token");
  });

  it.each([
    ["192.168.1.100:3773", "http://192.168.1.100:3773"],
    ["192.168.1.100", "http://192.168.1.100"],
    ["myserver.com:3000", "https://myserver.com:3000"],
    ["localhost:3773", "https://localhost:3773"],
    ["[fd7a:115c::1]:3773", "http://[fd7a:115c::1]:3773"],
    ["https://[::1]:3773", "https://[::1]:3773"],
    ["ws://box:3773", "ws://box:3773"],
    ["//https://example.com", "https://example.com"],
  ])("keeps %s", (typed, origin) => {
    expect(buildPairingUrl(typed, "abc")).toBe(`${origin}/#token=abc`);
  });

  it("reads the link lokal pair prints, without its scheme too", () => {
    for (const link of [
      "http://100.64.0.1:3780/pair#token=abc",
      "100.64.0.1:3780/pair#token=abc",
    ]) {
      expect(parsePairingUrl(link)).toEqual({ host: "http://100.64.0.1:3780", code: "abc" });
    }
  });

  it("leaves an address it cannot read for the connection to refuse", () => {
    const built = buildPairingUrl("ftp://remote.example.com", "abc");
    expect(() => resolveRemotePairingTarget({ pairingUrl: built })).toThrow("invalid");
  });
});

describe("extractPairingUrlFromQrPayload", () => {
  it("unwraps mobile deep links that carry an encoded pairing url", () => {
    expect(
      extractPairingUrlFromQrPayload(
        "lokal://pair?pairingUrl=https%3A%2F%2Fremote.example.com%2Fpair%23token%3Dpairing-token",
      ),
    ).toBe("https://remote.example.com/pair#token=pairing-token");
  });
});

describe("parsePairingUrl", () => {
  it("unwraps a pasted app link, including older fcode and t3code ones", () => {
    for (const scheme of ["lokal", "fcode", "t3code"]) {
      expect(
        parsePairingUrl(
          `${scheme}://pair?pairingUrl=http%3A%2F%2F100.64.0.1%3A3780%2Fpair%23token%3Dabc`,
        ),
      ).toEqual({ host: "http://100.64.0.1:3780", code: "abc" });
    }
  });

  it("shows the address the request goes to, not a name placed before it", () => {
    expect(parsePairingUrl("http://trusted.example@evil.example:3780/pair#token=abc").host).toBe(
      "http://evil.example:3780",
    );
    expect(
      parsePairingUrl(
        "https://app.example/pair?host=https%3A%2F%2Ftrusted.example%40evil.example#token=abc",
      ).host,
    ).toBe("https://evil.example");
  });

  it("reads hosted pairing links into backend host fields", () => {
    expect(
      parsePairingUrl(
        "https://pair.example.com/pair?host=https%3A%2F%2Fdesktop.tailnet.ts.net%2F#token=pairing-token",
      ),
    ).toEqual({
      host: "https://desktop.tailnet.ts.net",
      code: "pairing-token",
    });
  });
});
