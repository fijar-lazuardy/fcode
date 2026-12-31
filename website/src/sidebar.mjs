export const sidebarGroups = [
  {
    label: "Start here",
    collapsed: false,
    items: [
      { label: "Overview", link: "/docs/" },
      { label: "Install", slug: "install" },
      { label: "Remote access and pairing", slug: "remote-access" },
      { label: "Updating", slug: "updating" },
    ],
  },
  {
    label: "Working with agents",
    collapsed: true,
    items: [
      { label: "Messages and context", slug: "composer" },
      { label: "Working with threads", slug: "thread-sidebar" },
      { label: "Permission modes", slug: "permission-modes" },
      { label: "Workflows", slug: "workflows" },
      { label: "Visual replies", slug: "html-renders" },
      { label: "SnapShots", slug: "snap-shot" },
      { label: "Prompt links", slug: "prompt-links" },
      { label: "Voice input", slug: "voice-input" },
      { label: "Files in question answers", slug: "question-attachments" },
      { label: "Portable handoffs", slug: "portable-handoffs" },
      { label: "Activity log", slug: "activity-log" },
    ],
  },
  {
    label: "Code and projects",
    collapsed: true,
    items: [
      { label: "Source control", slug: "source-control" },
      { label: "Project settings", slug: "project-settings" },
      { label: "Multi-repo projects", slug: "multi-repo-projects" },
      { label: "Terminal", slug: "terminal" },
      { label: "Triage an issue", slug: "triage" },
    ],
  },
  {
    label: "Agents and providers",
    collapsed: true,
    items: [
      { label: "Claude", slug: "providers-claude" },
      { label: "Codex", slug: "providers-codex" },
      { label: "Antigravity", slug: "providers-antigravity" },
      { label: "Cursor", slug: "cursor" },
      { label: "OpenCode", slug: "providers-opencode" },
      { label: "Kiro", slug: "providers-kiro" },
      { label: "Pi", slug: "providers-pi" },
      { label: "Muse Code", slug: "providers-muse" },
      { label: "fx", slug: "providers-fx" },
      { label: "ACP providers", slug: "providers-acp" },
      { label: "Text generation models", slug: "text-generation" },
      { label: "Usage and limits", slug: "usage" },
    ],
  },
  {
    label: "Tools and connections",
    collapsed: true,
    items: [
      { label: "MCP servers and skills", slug: "tools" },
      { label: "Outside agents (MCP)", slug: "outside-agents" },
      { label: "Devices", slug: "devices" },
      { label: "Import browser sessions", slug: "browser-import" },
      { label: "Default browser", slug: "default-browser" },
      { label: "Guest links", slug: "guest-links" },
      { label: "Mobile notifications", slug: "mobile-notifications" },
    ],
  },
  {
    label: "Make it yours",
    collapsed: true,
    items: [
      { label: "Appearance and themes", slug: "appearance" },
      { label: "Keybindings", slug: "keybindings" },
      { label: "Keyboard focus", slug: "keyboard-focus" },
      { label: "Welcome page", slug: "welcome-page" },
    ],
  },
  {
    label: "Security and admin",
    collapsed: true,
    items: [
      { label: "Secrets", slug: "secrets" },
      { label: "1Password service account", slug: "secrets-1password-service-account" },
      { label: "1Password Connect", slug: "secrets-1password-connect" },
      { label: "Managed policy", slug: "managed-policy" },
    ],
  },
  {
    label: "Reference",
    collapsed: true,
    items: [
      { label: "Thread migration", slug: "thread-migration" },
      { label: "Open source licenses", slug: "open-source-licenses" },
    ],
  },
];

export const starlightSidebar = sidebarGroups.map((group) => ({
  label: group.label,
  collapsed: group.collapsed,
  items: group.items.map((item) => ({
    label: item.label,
    link: "slug" in item ? `/docs/${item.slug}/` : item.link,
  })),
}));

export function getSidebarGuideSlugs() {
  const seen = new Set();
  const duplicates = [];
  for (const group of sidebarGroups) {
    for (const item of group.items) {
      if (!("slug" in item)) continue;
      if (seen.has(item.slug)) duplicates.push(item.slug);
      seen.add(item.slug);
    }
  }
  if (duplicates.length > 0) {
    throw new Error(`Duplicate guide entries in website/src/sidebar.mjs: ${duplicates.join(", ")}`);
  }
  return seen;
}
