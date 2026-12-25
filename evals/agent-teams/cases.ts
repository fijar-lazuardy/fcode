/** One thread the lead worked on, as the server recorded it. */
export interface Outcome {
  readonly reply: string;
  /** The roles handed out, oldest first, with the model each ran on. */
  readonly delegated: ReadonlyArray<{ readonly role: string; readonly model: string }>;
  /** Subagents the lead's provider started by itself, past the team. */
  readonly nativeSubagents: number;
  /** Files changed while no implementation was handed out, so by the lead itself. */
  readonly leadEdits: number;
}

export interface Case {
  readonly id: string;
  readonly prompt: string;
  /** The implementation role is on a provider that is switched off. */
  readonly implementationOff?: true;
  /** Enough has happened to judge the lead, so the rest of the work can be cut off. */
  readonly decided?: (outcome: Outcome) => boolean;
  readonly problems: (outcome: Outcome) => ReadonlyArray<string>;
}

const roles = (outcome: Outcome) => outcome.delegated.map((task) => task.role);
const problemsOf = (checks: Record<string, boolean>) =>
  Object.entries(checks).flatMap(([problem, found]) => (found ? [problem] : []));

export const NAMED_MODEL = "claude-haiku-5-5";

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
];
