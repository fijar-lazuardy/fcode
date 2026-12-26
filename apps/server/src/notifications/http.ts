import {
  PHONE_NOTIFICATION_ANSWER_PATH,
  PhoneNotificationAnswerReply,
  PhoneNotificationAnswerRequest,
  type PhoneNotificationAnswerResult,
} from "@t3tools/contracts";
import * as ByteSize from "effect/ByteSize";
import * as Effect from "effect/Effect";
import * as Schema from "effect/Schema";
import { HttpRouter, HttpServerRequest, HttpServerResponse } from "effect/http";
import * as HttpIncomingMessage from "effect/http/HttpIncomingMessage";

import * as PhoneApprovalAnswers from "./PhoneApprovalAnswers.ts";

const MAX_BODY_BYTES = 1024;
const decodeRequest = Schema.decodeUnknownEffect(PhoneNotificationAnswerRequest);

const reply = (result: PhoneNotificationAnswerResult, status = 200) =>
  HttpServerResponse.jsonUnsafe(
    { type: "t3.phone-notification-answer", result } satisfies PhoneNotificationAnswerReply,
    { status, headers: { "cache-control": "no-store" } },
  );

// Unauthenticated but for the token in the body, so the body is capped and nothing about it is
// logged: a decode error would quote the token.
const readBody = Effect.gen(function* () {
  const request = yield* HttpServerRequest.HttpServerRequest;
  if (Number(request.headers["content-length"] ?? "0") > MAX_BODY_BYTES) return undefined;
  return yield* request.json.pipe(
    Effect.provideService(HttpIncomingMessage.MaxBodySize, ByteSize.bytes(MAX_BODY_BYTES)),
    Effect.flatMap(decodeRequest),
    Effect.orElseSucceed(() => undefined),
  );
});

// The service is taken while the route is built, so `Layer.provide` can supply it.
export const layer = HttpRouter.use(
  Effect.fnUntraced(function* (router) {
    const answers = yield* PhoneApprovalAnswers.PhoneApprovalAnswers;
    yield* router.add(
      "POST",
      PHONE_NOTIFICATION_ANSWER_PATH,
      Effect.gen(function* () {
        const body = yield* readBody;
        if (body === undefined) return reply("failed", 400);
        const result = yield* answers.answer(body.token);
        // The phone takes a server error for an answer it cannot confirm.
        return result === "unknown" ? reply("failed", 500) : reply(result);
      }),
    );
  }),
);
