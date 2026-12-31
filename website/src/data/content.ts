export const repo = "https://github.com/fijar-lazuardy/fcode";
export const desktopGuide = `${repo}/blob/main/desktop/README.md`;
export const macGuide = `${desktopGuide}#macos`;
export const sourceGuide = `${repo}#install-from-source`;
export const releases = `${repo}/releases`;
export const download = `${releases}/latest/download`;

export const agents = [
  { id: "claude", name: "Claude" },
  { id: "codex", name: "Codex" },
  { id: "antigravity", name: "Antigravity" },
] as const;

export const tasks: ReadonlyArray<{ name: string; agent: (typeof agents)[number]["id"] }> = [
  { name: "Plan the migration", agent: "claude" },
  { name: "Rewrite the queries", agent: "codex" },
  { name: "Update the dashboard", agent: "antigravity" },
  { name: "Review everything", agent: "claude" },
];
