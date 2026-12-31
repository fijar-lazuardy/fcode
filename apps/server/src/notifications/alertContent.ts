// @effect-diagnostics nodeBuiltinImport:off - fingerprints what a request asked.
import * as NodeCrypto from "node:crypto";

import type {
  OrchestrationV2RuntimeRequest,
  OrchestrationV2TurnItem,
  RuntimeRequestId,
  ThreadId,
} from "@t3tools/contracts";
import * as Effect from "effect/Effect";
import * as Option from "effect/Option";

import * as ProjectionStore from "../orchestration-v2/ProjectionStore.ts";
import * as ProjectStore from "../orchestration-v2/ProjectStore.ts";
import { visibleText } from "./sealedContent.ts";

export const sha256 = (text: string) => NodeCrypto.createHash("sha256").update(text).digest("hex");

/** What a notification says about a thread, beyond its ids. */
export interface PhoneAlertDetails {
  readonly title: string;
  readonly project?: string;
  readonly detail?: string;
  /** Set when the request may be answered from the notification. */
  readonly approval?: {
    readonly threadId: ThreadId;
    readonly requestId: RuntimeRequestId;
    readonly fingerprint: string;
  };
}

/**
 * What an approval request asks, and whether a notification may answer it. Read when the alert
 * goes out and again when a button is pressed, so both judge it the same way.
 */
export function approvalFacts(
  request: OrchestrationV2RuntimeRequest,
  item: OrchestrationV2TurnItem | undefined,
) {
  if (item?.type !== "approval_request") return undefined;
  const text =
    [item.prompt, item.title, item.reason]
      .map((value) => visibleText(value ?? ""))
      .find((value) => value !== "") ?? "";
  const decisions = item.options?.map((option) => option.decision);
  return {
    detail: text === "" || !item.appName ? text : `${item.appName}: ${text}`,
    fingerprint: sha256(
      JSON.stringify([
        request.kind,
        item.requestKind,
        item.prompt,
        item.title,
        item.reason,
        item.appName,
        item.fullAccessOverride,
        item.options?.map((option) => [option.decision, option.label, option.warning]),
      ]),
    ),
    answerable:
      text !== "" &&
      request.status === "pending" &&
      request.responseCapability.type === "live" &&
      request.userOnly !== true &&
      request.kind !== "user_input" &&
      request.kind !== "auth_refresh" &&
      request.kind !== "dynamic_tool_call" &&
      (decisions === undefined ||
        (decisions.includes("accept") && decisions.includes("decline"))) &&
      !item.options?.some(
        (option) =>
          (option.decision === "accept" || option.decision === "decline") &&
          option.warning !== undefined,
      ),
  };
}

/** Null when the thread is gone. */
export const readAlertDetails = Effect.fn("PhoneNotifications.readAlertDetails")(function* (input: {
  readonly kind: "approval" | "question" | "finished" | "failed";
  /** The thread the alert opens. */
  readonly threadId: ThreadId;
  /** The thread that asked: a worker's, when the alert opens its parent. */
  readonly requestThreadId: ThreadId;
  readonly requestId?: RuntimeRequestId;
}) {
  const projections = yield* ProjectionStore.ProjectionStoreV2;
  const projects = yield* ProjectStore.ProjectStoreV2;
  const shell = yield* projections.getThreadShell(input.threadId);
  if (shell === null) return null;
  const project =
    shell.projectId === null
      ? undefined
      : Option.getOrUndefined(yield* projects.getShell(shell.projectId))?.title;
  const base: PhoneAlertDetails = {
    title: shell.title,
    ...(project === undefined ? {} : { project }),
  };
  const { requestId, requestThreadId } = input;
  if (requestId === undefined) return base;
  const { request, item } = yield* projections.getRuntimeResponseContext(
    requestThreadId,
    requestId,
  );

  if (input.kind === "approval") {
    const facts = request === undefined ? undefined : approvalFacts(request, item);
    if (facts === undefined) return base;
    return {
      ...base,
      detail: facts.detail,
      ...(facts.answerable
        ? {
            approval: {
              threadId: requestThreadId,
              requestId,
              fingerprint: facts.fingerprint,
            },
          }
        : {}),
    } satisfies PhoneAlertDetails;
  }

  if (item?.type === "user_input_request") {
    const [first, ...rest] = item.questions;
    if (first === undefined) return base;
    return {
      ...base,
      detail: rest.length === 0 ? first.question : `${first.question} +${rest.length}`,
    };
  }
  // Secret and link cards wait as questions, under their turn item's id.
  const { turnItems } = yield* projections.getThreadRecords(requestThreadId, ["turnItems"], {
    turnItemTypes: ["secret_request", "link_request"],
  });
  const card = turnItems.find((candidate) => String(candidate.id) === String(requestId));
  // Never a value. A link card's label is unverified text from the other machine.
  if (card?.type === "secret_request") return { ...base, detail: `${card.label}\n${card.reason}` };
  if (card?.type === "link_request") return { ...base, detail: card.reason };
  return base;
});
