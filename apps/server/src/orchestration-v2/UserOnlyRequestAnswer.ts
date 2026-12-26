import * as Context from "effect/Context";

/** Set only for requests sent directly by the user's own websocket connection. */
export const UserOnlyRequestAnswerAllowed = Context.Reference<boolean>(
  "t3/orchestration-v2/UserOnlyRequestAnswerAllowed",
  { defaultValue: () => false },
);
