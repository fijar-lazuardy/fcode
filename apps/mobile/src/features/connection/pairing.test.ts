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

describe("extractPairingUrlFromQrPayload", () => {
  it("unwraps mobile deep links that carry an encoded pairing url", () => {
    expect(
      extractPairingUrlFromQrPayload(
        "fcode://pair?pairingUrl=https%3A%2F%2Fremote.example.com%2Fpair%23token%3Dpairing-token",
      ),
    ).toBe("https://remote.example.com/pair#token=pairing-token");
  });
});

describe("parsePairingUrl", () => {
  it("unwraps a pasted app link, including an older t3code one", () => {
    for (const scheme of ["fcode", "t3code"]) {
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
