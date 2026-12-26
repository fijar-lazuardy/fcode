// @effect-diagnostics nodeBuiltinImport:off - checking that a private key parses needs node:crypto.
import * as NodeCrypto from "node:crypto";

import * as Option from "effect/Option";
import * as Schema from "effect/Schema";

export const SERVICE_ACCOUNT_SECRET = "firebase-service-account";

export interface ServiceAccount {
  readonly projectId: string;
  readonly clientEmail: string;
  readonly privateKey: string;
}

const decodeJson = Schema.decodeUnknownOption(
  Schema.fromJsonString(Schema.Record(Schema.String, Schema.Unknown)),
);

type ServiceAccountProblem = "json" | "type" | "project_id" | "client_email" | "private_key";

const isText = (value: unknown): value is string => typeof value === "string" && value.length > 0;

function isRsaPrivateKey(pem: string): boolean {
  try {
    return NodeCrypto.createPrivateKey(pem).asymmetricKeyType === "rsa";
  } catch {
    return false;
  }
}

/**
 * Names the field that is wrong and nothing else, since everything here is secret. `token_uri`
 * is ignored on purpose: the key is only ever used against Google's own host.
 */
export function parseServiceAccount(
  text: string,
):
  | { readonly account: ServiceAccount; readonly problem?: never }
  | { readonly account?: never; readonly problem: ServiceAccountProblem } {
  const json = Option.getOrUndefined(decodeJson(text));
  if (json === undefined) return { problem: "json" };
  if (json.type !== "service_account") return { problem: "type" };
  const { project_id: projectId, client_email: clientEmail, private_key: privateKey } = json;
  if (!isText(projectId)) return { problem: "project_id" };
  if (!isText(clientEmail)) return { problem: "client_email" };
  if (!isText(privateKey) || !isRsaPrivateKey(privateKey)) return { problem: "private_key" };
  return { account: { projectId, clientEmail, privateKey } };
}
