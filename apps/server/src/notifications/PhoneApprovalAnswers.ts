import {
  AuthOrchestrationOperateScope,
  CommandId,
  type PhoneNotificationAnswerResult,
} from "@t3tools/contracts";
import * as Context from "effect/Context";
import * as DateTime from "effect/DateTime";
import * as Effect from "effect/Effect";
import * as Exit from "effect/Exit";
import * as Layer from "effect/Layer";
import * as Semaphore from "effect/Semaphore";

import * as SessionStore from "../auth/SessionStore.ts";
import * as ProjectionStore from "../orchestration-v2/ProjectionStore.ts";
import * as ThreadManagementService from "../orchestration-v2/ThreadManagementService.ts";
import * as ServerRuntimeStartup from "../serverRuntimeStartup.ts";
import { approvalFacts, sha256 } from "./alertContent.ts";
import * as PhoneNotifications from "./PhoneNotifications.ts";

/** Answers an approval for a button pressed on a phone notification. */
export class PhoneApprovalAnswers extends Context.Service<
  PhoneApprovalAnswers,
  {
    /** The token is the whole authentication. */
    readonly answer: (token: string) => Effect.Effect<PhoneNotificationAnswerResult>;
  }
>()("t3/notifications/PhoneApprovalAnswers") {}

const make = Effect.gen(function* () {
  const notifications = yield* PhoneNotifications.PhoneNotifications;
  const sessions = yield* SessionStore.SessionStore;
  const projections = yield* ProjectionStore.ProjectionStoreV2;
  const threads = yield* ThreadManagementService.ThreadManagementService;
  const startup = yield* ServerRuntimeStartup.ServerRuntimeStartup;
  // Presses are rare, so one at a time: two of them cannot both find a request pending.
  const answering = yield* Semaphore.make(1);

  const mayAnswer = Effect.fnUntraced(function* (grant: PhoneNotifications.AnswerGrant) {
    const now = yield* DateTime.now;
    return (yield* sessions.listActive()).some(
      (session) =>
        session.sessionId === grant.sessionId &&
        DateTime.isGreaterThan(session.expiresAt, now) &&
        session.scopes.includes(AuthOrchestrationOperateScope),
    );
  });

  /** What a request that no longer waits says about this button. */
  const settled = (
    grant: PhoneNotifications.AnswerGrant,
    request: {
      readonly status: string;
      readonly decision?: string | undefined;
    },
  ): PhoneNotificationAnswerResult => {
    if (request.status !== "resolved") return "expired";
    // An earlier press of this button got through and its reply was lost.
    return grant.pair.usedBy === grant.tokenHash && request.decision === grant.decision
      ? grant.decision === "accept"
        ? "allowed"
        : "declined"
      : "already_answered";
  };

  const answerGrant = Effect.fnUntraced(function* (grant: PhoneNotifications.AnswerGrant) {
    if (!(yield* mayAnswer(grant))) return "not_allowed";
    const { pair } = grant;
    if (pair.usedBy !== null && pair.usedBy !== grant.tokenHash) return "already_answered";
    if (pair.result !== null) return pair.result;

    const read = projections.getRuntimeResponseContext(grant.threadId, grant.requestId);
    const { request, item } = yield* read;
    if (request === undefined) return "expired";
    if (request.status !== "pending") return settled(grant, request);
    if (request.responseCapability.type !== "live") return "expired";
    const facts = approvalFacts(request, item);
    if (facts?.fingerprint !== grant.fingerprint) return "changed";
    if (!facts.answerable) return "not_allowed";

    pair.usedBy = grant.tokenHash;
    // Fixed, so pressing again after a lost reply answers nothing twice.
    const id = sha256(`${grant.threadId}\0${grant.requestId}`);
    const exit = yield* Effect.exit(
      startup.enqueueCommand(
        threads.dispatch({
          type: "runtime-request.respond",
          commandId: CommandId.make(`command:phone-notification:${id}:${grant.decision}`),
          threadId: grant.threadId,
          requestId: grant.requestId,
          decision: grant.decision,
        }),
      ),
    );
    if (Exit.isSuccess(exit)) {
      pair.result = grant.decision === "accept" ? "allowed" : "declined";
      return pair.result;
    }
    yield* Effect.logWarning("notification answer was not dispatched", {
      threadId: grant.threadId,
    });
    // The request says what happened better than the error does.
    const after = (yield* read).request;
    return after === undefined || after.status === "pending" ? "failed" : settled(grant, after);
  });

  const answer: PhoneApprovalAnswers["Service"]["answer"] = Effect.fn(
    "PhoneApprovalAnswers.answer",
  )(function* (token) {
    return yield* answering.withPermits(1)(
      Effect.gen(function* () {
        const grant = yield* notifications.findAnswerGrant(token);
        return grant === undefined ? "expired" : yield* answerGrant(grant);
      }).pipe(
        Effect.catchCause(() =>
          Effect.logWarning("notification answer failed").pipe(
            Effect.as<PhoneNotificationAnswerResult>("failed"),
          ),
        ),
      ),
    );
  });

  return PhoneApprovalAnswers.of({ answer });
});

export const layer = Layer.effect(PhoneApprovalAnswers, make);
