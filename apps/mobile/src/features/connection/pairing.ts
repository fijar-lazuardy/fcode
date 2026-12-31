import {
  readHostedPairingRequest,
  readPairingAppLink,
  withRemoteScheme,
} from "@t3tools/shared/remote";
import { parseUrl } from "@t3tools/shared/url";
import * as Schema from "effect/Schema";
import { msg } from "gt-react-native";

import { m } from "../../i18n/messages";

function isIpLiteral(host: string): boolean {
  try {
    const hostname = new URL(`http://${host}`).hostname.replace(/^\[|\]$/g, "");
    if (hostname.includes(":")) return true;

    const octets = hostname.split(".");
    return (
      octets.length === 4 &&
      octets.every((octet) => /^\d{1,3}$/.test(octet) && Number(octet) <= 255)
    );
  } catch {
    return false;
  }
}

/**
 * The URL a request would go to for a typed or linked address, or null when there is none. A bare
 * IP defaults to http and a bare name to https.
 */
function readServerUrl(address: string): URL | null {
  const url = parseUrl(withRemoteScheme(address, (bare) => (isIpLiteral(bare) ? "http" : "https")));
  return url && /^(?:https?|wss?):$/.test(url.protocol) ? url : null;
}

// Scheme and host only: user info, path, query and hash never reach the address box or the request.
const originOf = (url: URL) => `${url.protocol}//${url.host}`;

export class PairingQrPayloadEmptyError extends Schema.TaggedError<PairingQrPayloadEmptyError>()(
  "PairingQrPayloadEmptyError",
  {},
) {
  override get message(): string {
    return m(msg("Scanned QR code did not contain a pairing URL."));
  }
}

export function buildPairingUrl(host: string, code: string): string {
  const h = host.trim();
  const c = code.trim();
  if (!h) return "";

  const url = readServerUrl(h);
  // Unreadable addresses pass through for the connection to refuse.
  if (!url) return c ? `${h}#token=${c}` : h;
  return c ? `${originOf(url)}/#${new URLSearchParams([["token", c]])}` : originOf(url);
}

export function parsePairingUrl(url: string): { host: string; code: string } {
  const trimmed = readPairingAppLink(url.trim()) ?? url.trim();
  if (!trimmed) return { host: "", code: "" };

  const parsed = readServerUrl(trimmed);
  if (!parsed) return { host: trimmed, code: "" };

  const hosted = readHostedPairingRequest(parsed);
  if (hosted) {
    const server = readServerUrl(hosted.host);
    return { host: server ? originOf(server) : hosted.host, code: hosted.token };
  }

  const hashToken = new URLSearchParams(parsed.hash.slice(1)).get("token");
  return {
    host: originOf(parsed),
    code: hashToken || parsed.searchParams.get("token") || "",
  };
}

export function extractPairingUrlFromQrPayload(payload: string): string {
  const trimmed = payload.trim();
  if (!trimmed) {
    throw new PairingQrPayloadEmptyError({});
  }

  return readPairingAppLink(trimmed) ?? trimmed;
}
