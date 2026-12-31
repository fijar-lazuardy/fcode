# FCode Fork Plan

**Date**: 2026-11-25  
**Fork of**: T3 Code  
**Goal**: Minimal, private, low-RAM coding agent UI

---

## Simplified Scope

| Component        | Decision   | Rationale                                                |
| ---------------- | ---------- | -------------------------------------------------------- |
| `apps/server`    | ✅ Keep    | Core t3 CLI - runs agents, manages threads (Node.js 26+) |
| `apps/web`       | ❌ Remove  | Not needed - desktop connects directly                   |
| `apps/desktop`   | ✅ Rewrite | Electron → mygo.run                                      |
| `apps/mobile`    | ✅ Keep    | Android connects via WebSocket                           |
| `apps/marketing` | ❌ Remove  | Not needed                                               |
| Clerk auth       | ❌ Remove  | Tailscale handles network trust                          |
| T3 Connect       | ❌ Remove  | Tailscale replaces relay                                 |
| Telemetry        | ❌ Remove  | Privacy requirement                                      |

**Auth model**: Simple generated PIN for pairing (like existing), over Tailscale. No cloud identity.

---

## What We're Building

```
┌─────────────────────────────────────────────────────────────┐
│                        TAILNET                               │
│                                                              │
│  ┌──────────────┐     WebSocket      ┌──────────────────┐   │
│  │   Desktop    │◄──────────────────►│     Server       │   │
│  │  (mygo.run)  │      + PIN         │    (t3 CLI)      │   │
│  └──────────────┘                    └──────────────────┘   │
│                                              ▲               │
│  ┌──────────────┐     WebSocket              │               │
│  │   Android    │◄───────────────────────────┘               │
│  │    (RN)      │      + PIN                                 │
│  └──────────────┘                                            │
│                                                              │
└─────────────────────────────────────────────────────────────┘
```

---

## Execution Plan

### Phase 1: Strip & Clean (3-4 days)

**Goal**: Remove unwanted features from monorepo, verify it still works.

#### 1.1 Remove Telemetry

| Task                     | Files                                          |
| ------------------------ | ---------------------------------------------- |
| Delete server telemetry  | `apps/server/src/telemetry/`                   |
| Delete desktop telemetry | `apps/desktop/src/telemetry/`                  |
| Remove PostHog dep       | `package.json` references                      |
| Stub analytics calls     | Grep for `analytics.track`, replace with no-op |
| Remove env checks        | `T3CODE_TELEMETRY_ENABLED`                     |

#### 1.2 Remove Clerk Auth

| Task                   | Files                                            |
| ---------------------- | ------------------------------------------------ |
| Remove Clerk deps      | `@clerk/electron`, `@clerk/react`, `@clerk/expo` |
| Remove auth UI         | Sign-in flows, account management                |
| Remove T3 Connect      | `packages/client-runtime/src/relay/`             |
| Simplify session model | Keep PIN-based pairing only                      |

#### 1.3 Remove Web App

| Task                             | Notes                    |
| -------------------------------- | ------------------------ |
| Delete `apps/web`                | ~2,183 files             |
| Delete `apps/marketing`          | Marketing site           |
| Remove web from server bundle    | Server won't host web UI |
| Update `packages/client-runtime` | Remove web-specific code |

#### 1.4 Verify Server + Mobile Still Work

- Server starts and accepts connections
- Mobile app connects via WebSocket
- PIN pairing works
- Agent threads run

---

### Phase 2: Desktop Rewrite (2-3 weeks)

**Goal**: Replace Electron with mygo.run, minimal feature set.

#### 2.1 Core Architecture

```
mygo.run app
├── main.go              # App entry, window management
├── ws/                  # WebSocket client to t3 server
│   ├── client.go        # Connection, reconnect logic
│   └── protocol.go      # Message types (from contracts)
├── ui/                  # Native UI (not WebView)
│   ├── chat.go          # Thread/message display
│   ├── input.go         # Command input
│   └── sidebar.go       # Thread list, project picker
├── pin/                 # PIN pairing
│   └── pair.go          # Generate/validate PINs
└── config/              # Local settings
    └── store.go         # SQLite or JSON config
```

#### 2.2 Features to Port

| Feature              | Priority | Notes                    |
| -------------------- | -------- | ------------------------ |
| WebSocket connection | P0       | Core functionality       |
| PIN pairing          | P0       | Auth mechanism           |
| Thread display       | P0       | View agent conversations |
| Message input        | P0       | Send commands            |
| Thread list          | P1       | Navigate between threads |
| Project switching    | P1       | Change working directory |
| Settings             | P2       | Server URL, theme        |
| Notifications        | P3       | Optional                 |

#### 2.3 Features to Drop

- `speech/` - Voice input
- `preview/` - File previews
- `wsl/` - WSL integration (Windows-only, not needed)
- `snapShot/` - Snapshots
- `ssh/` - SSH key management (server handles this)
- Auto-updater (manual updates fine)
- Windows support - targeting macOS + Linux only

#### 2.4 RAM Target

| Component    | Electron   | mygo.run Target |
| ------------ | ---------- | --------------- |
| Base runtime | ~150MB     | ~20MB           |
| Per window   | ~100MB     | ~10MB           |
| **Total**    | **~250MB** | **~30-50MB**    |

---

### Phase 3: Repo Separation (1 week)

**Goal**: Clean independent repos.

#### Final Structure

```
fcode/
├── server/           # t3 CLI fork
│   ├── src/
│   └── package.json  # Standalone, publishable
│
├── desktop/          # mygo.run app
│   ├── main.go
│   └── go.mod
│
└── mobile/           # Android app
    ├── src/
    └── package.json  # Expo/RN standalone
```

#### 3.1 Server Repo

- Copy `apps/server` + required packages
- Vendor or publish: `contracts`, `shared`, `provider-*`
- Remove web embedding
- Standalone `npm install && npm start`
- **Runtime**: Node.js 26+ (use fnm: `fnm use 26`)
- Add `.node-version` file with `26` for fnm auto-switching

#### 3.2 Desktop Repo

- Pure Go, no Node.js
- WebSocket client, PIN auth
- Single `go build` output

#### 3.3 Mobile Repo

- Copy `apps/mobile` + `client-runtime`
- Remove iOS (Android-only focus)
- Vendor `contracts`, `shared`
- Standalone Expo build

---

## Effort Summary

| Phase                    | Duration  | Complexity            |
| ------------------------ | --------- | --------------------- |
| Phase 1: Strip & Clean   | 3-4 days  | Low - mostly deletion |
| Phase 2: Desktop Rewrite | 2-3 weeks | Medium - new codebase |
| Phase 3: Repo Separation | 1 week    | Low - copy & prune    |

**Total: ~4-5 weeks**

---

## Detailed Task Breakdown

### Week 1: Strip & Clean

- [ ] Day 1-2: Remove telemetry (server + desktop)
- [ ] Day 2-3: Remove Clerk auth, T3 Connect
- [ ] Day 3-4: Remove web app, marketing
- [ ] Day 4: Test server + mobile still work

### Week 2-3: Desktop Rewrite

- [ ] Day 1-2: mygo.run setup, window management
- [ ] Day 3-4: WebSocket client, protocol types
- [ ] Day 5-6: PIN pairing flow
- [ ] Week 2 Day 1-3: Chat UI (thread display, input)
- [ ] Week 2 Day 4-5: Thread list, project switching
- [ ] Week 3: Polish, settings, edge cases

### Week 4: Repo Separation

- [ ] Day 1-2: Extract server repo
- [ ] Day 2-3: Extract mobile repo (Android-only)
- [ ] Day 4-5: Documentation, build scripts

### Week 5: Buffer

- Testing across devices
- Bug fixes
- README and setup docs

---

## Dependencies to Understand

### From `packages/contracts`

Core wire protocol types needed in Go:

- `ThreadMessage` - Message structure
- `Turn` - Agent turn data
- `RpcMessage` - WebSocket RPC format
- `PairingRequest/Response` - PIN auth flow

### From `packages/shared`

Utility functions (may need Go ports):

- Message parsing
- ID generation
- Time formatting

### Server API Surface

Key WebSocket events to handle:

- `thread.created` / `thread.updated`
- `turn.started` / `turn.completed`
- `message.appended`
- `connection.paired`

---

## Risk Mitigation

| Risk                 | Mitigation                                                 |
| -------------------- | ---------------------------------------------------------- |
| mygo.run immaturity  | Spike first week: build hello-world, test on macOS + Linux |
| Protocol changes     | Pin to specific server version, version the wire format    |
| Effect-TS complexity | Only server uses Effect; desktop is pure Go                |
| Mobile breaks        | Test mobile early in Phase 1                               |

---

## Success Criteria

- [ ] Server runs standalone, no telemetry, no Clerk
- [ ] Desktop (macOS + Linux) connects via Tailscale + PIN, uses <50MB RAM
- [ ] Android app connects and displays threads
- [ ] Three independent repos, each buildable alone
- [ ] No data sent to external services

---

## Open Questions

1. **mygo.run platform support** - Confirm macOS + Linux work well
2. **Provider keys** - Where does desktop store API keys? (server-side only?)
3. **Mobile scope** - Android-only, or keep iOS option open?
4. **Offline mode** - Should desktop cache threads locally?
