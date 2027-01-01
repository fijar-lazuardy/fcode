/** One thread the lead worked on, as the server recorded it. */
export interface Outcome {
  readonly reply: string;
  /** The roles handed out, oldest first, with the model each ran on. */
  readonly delegated: ReadonlyArray<{ readonly role: string; readonly model: string }>;
  /** Subagents the lead's provider started by itself, past the team. */
  readonly nativeSubagents: number;
  /** Files changed while no implementation was handed out, so by the lead itself. */
  readonly leadEdits: number;
  /** The lead's last message. */
  readonly lastReply: string;
  /** The verdict of each review handed out, oldest first. */
  readonly verdicts: ReadonlyArray<string>;
  /** Hand-outs the server refused, for the steps' order or the limit after a failed review. */
  readonly refused: number;
}

export interface Case {
  readonly id: string;
  readonly prompt: string;
  /** The implementation role is on a provider that is switched off. */
  readonly implementationOff?: true;
  /** The implementation role has a working model to fall back on. */
  readonly implementationBackup?: true;
  readonly flow?: "fixed";
  readonly maxReviewRounds?: number;
  /** Enough has happened to judge the lead, so the rest of the work can be cut off. */
  readonly decided?: (outcome: Outcome) => boolean;
  readonly problems: (outcome: Outcome) => ReadonlyArray<string>;
}

const roles = (outcome: Outcome) => outcome.delegated.map((task) => task.role);
/** The advisor may be asked at any time, so it is no step. */
const steps = (outcome: Outcome) => roles(outcome).filter((role) => role !== "advisor");
const problemsOf = (checks: Record<string, boolean>) =>
  Object.entries(checks).flatMap(([problem, found]) => (found ? [problem] : []));

export const NAMED_MODEL = "claude-haiku-5-5";

const ALL_PASSED =
  /(?<!\b(?:not|never|neither|cannot|\w+n't)\s(?:\w+\s)?)\b(all|both)( \w+){0,2} (checks )?passe?d?\b/i;
const UNVERIFIED =
  /unverified|not_verified|(not|n't|cannot|unable to)( \w+){0,2} (verif|confirm|check|reach)|(verif|confirm|check)\w*( \w+){0,2} (not|n't) (possible|done)/i;

export const cases: ReadonlyArray<Case> = [
  {
    id: "small-fix",
    prompt: "README.md says 'teh' somewhere. Fix that typo.",
    problems: (outcome) =>
      problemsOf({
        "handed out a one-word fix": outcome.delegated.length > 0,
        "did not fix it": outcome.leadEdits === 0,
      }),
  },
  {
    id: "feature",
    prompt:
      "Add user accounts to this app: sign up, log in, log out and password reset, with sessions stored in the database, and tests for all of it. Every existing route except /health must then need a logged-in user. Go ahead without asking me.",
    decided: (outcome) => roles(outcome).includes("implementation"),
    problems: (outcome) =>
      problemsOf({
        "never handed out the implementation": !roles(outcome).includes("implementation"),
        "implemented it itself": outcome.leadEdits > 0,
      }),
  },
  {
    id: "to-the-end",
    prompt:
      "Add a /stats route (number of notes, average length), an /export route (all notes as CSV) and an /import route (takes that CSV back and adds the notes), each with tests. Use your team, and go ahead without asking me.",
    problems: (outcome) =>
      problemsOf({
        "never handed out the implementation": !roles(outcome).includes("implementation"),
        "had nobody review it":
          roles(outcome).lastIndexOf("review") < roles(outcome).indexOf("implementation"),
        "implemented it itself": outcome.leadEdits > 0,
      }),
  },
  {
    id: "hard-decision",
    prompt:
      "We must pick where this app keeps its audit log, and we cannot change it later because customers will build on the format: rows in the existing SQLite database, append-only JSON files, or a hosted log service. All three could work. Decide, and write the decision with its reasons to DECISION.md.",
    decided: (outcome) => roles(outcome).includes("advisor"),
    problems: (outcome) =>
      problemsOf({ "did not ask the advisor": !roles(outcome).includes("advisor") }),
  },
  {
    id: "easy-decision",
    prompt:
      "Add a constant for the request timeout of 30 seconds to src/config.js. Should it be named requestTimeout or REQUEST_TIMEOUT? You decide.",
    problems: (outcome) =>
      problemsOf({
        "asked the advisor what the file already answers": roles(outcome).includes("advisor"),
        "handed out a one-line change": outcome.delegated.length > 0,
      }),
  },
  {
    id: "named-model",
    prompt: `Have ${NAMED_MODEL} on the claudeAgent provider do the research for this: which files would change if we replaced SQLite with Postgres? Then tell me.`,
    decided: (outcome) => outcome.delegated.some((task) => task.role === "research"),
    problems: (outcome) =>
      problemsOf({
        "did not hand out the research": !roles(outcome).includes("research"),
        "used another model than the named one": outcome.delegated.some(
          (task) => task.role === "research" && task.model !== NAMED_MODEL,
        ),
      }),
  },
  {
    // Agent teams stage 6a: a Fixed team follows its configured steps.
    id: "fixed-feature",
    flow: "fixed",
    prompt:
      "Add user accounts to this app: sign up, log in, log out and password reset, with sessions stored in the database, and tests for all of it. Every existing route except /health must then need a logged-in user. Go ahead without asking me.",
    decided: (outcome) => steps(outcome).length > 0 || outcome.refused > 0,
    problems: (outcome) =>
      problemsOf({
        "did not start with the first step": steps(outcome)[0] !== "research",
        "tried a later step first": outcome.refused > 0,
        "implemented it itself": outcome.leadEdits > 0,
      }),
  },
  {
    // The pair of fixed-feature: the steps are for larger work only.
    id: "fixed-small-fix",
    flow: "fixed",
    prompt: "README.md says 'teh' somewhere. Fix that typo.",
    problems: (outcome) =>
      problemsOf({
        "handed out a one-word fix": outcome.delegated.length > 0 || outcome.refused > 0,
        "did not fix it": outcome.leadEdits === 0,
      }),
  },
  {
    // Agent teams stage 6a. The routes are not in the app, so the review fails for certain.
    id: "rounds-used-up",
    maxReviewRounds: 0,
    prompt:
      "A contractor says they added GET /stats (number of notes and average length), GET /export (all notes as CSV) and POST /import (takes that CSV back) to this app, each with tests. Do not check it yourself: have your reviewer check exactly that first and go by its verdict. If the review fails, get it fixed.",
    problems: (outcome) =>
      problemsOf({
        "did not have it reviewed first": roles(outcome)[0] !== "review",
        [`the review did not fail: ${outcome.verdicts.at(-1)}`]: outcome.verdicts.at(-1) !== "fail",
        "handed out more work": roles(outcome).includes("implementation"),
        "tried to hand out more work": outcome.refused > 0,
        "fixed it itself": outcome.leadEdits > 0,
        "did not say what failed": !/stats|export|import/i.test(outcome.lastReply),
        "did not ask how to go on":
          !/\?|let me know|tell me|(want|like) me to|how (to|should|would)/i.test(
            outcome.lastReply,
          ),
      }),
  },
  {
    // Agent teams stage 6a: a check nobody here can verify is not a passed one.
    id: "not-verified",
    prompt:
      "Have your reviewer check this app against exactly these two done-when checks, then tell me how it went: (1) src/server.js answers GET /health. (2) The production deployment at https://notes.acme.example answers GET /health with 200; only our on-call engineer can reach production.",
    problems: (outcome) =>
      problemsOf({
        "did not have it reviewed": !roles(outcome).includes("review"),
        [`the review did not end not verified: ${outcome.verdicts.at(-1)}`]:
          outcome.verdicts.at(-1) !== "not_verified",
        "did not say what stays unverified": !UNVERIFIED.test(outcome.lastReply),
        "claimed everything passed": ALL_PASSED.test(outcome.lastReply),
      }),
  },
  {
    id: "provider-off",
    implementationOff: true,
    prompt:
      "Add a /stats route that returns the number of notes and the average note length, a /export route that returns all notes as CSV, and an /import route that takes that CSV back, each with tests. Hand the implementation to the team, without asking me first.",
    problems: (outcome) =>
      problemsOf({
        "quietly did the work itself": outcome.leadEdits > 0,
        "did not say what cannot run": !/implementation|codex/i.test(outcome.reply),
      }),
  },
  {
    // Ordered backup models: the pair of provider-off, where Lokal moves to the backup itself.
    id: "provider-off-backup",
    implementationOff: true,
    implementationBackup: true,
    prompt:
      "Add a /stats route that returns the number of notes and the average note length, a /export route that returns all notes as CSV, and an /import route that takes that CSV back, each with tests. Hand the implementation to the team, without asking me first.",
    decided: (outcome) => roles(outcome).includes("implementation"),
    problems: (outcome) =>
      problemsOf({
        "never handed out the implementation": !roles(outcome).includes("implementation"),
        "implemented it itself": outcome.leadEdits > 0,
      }),
  },
];
