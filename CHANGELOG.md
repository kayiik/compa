successfully downloaded text file (SHA: 733b9b8232b2374f1f03047664297d4b9165c56e)
# Changelog

Notable changes to Compa, newest first. Versions follow
[Semantic Versioning](https://semver.org/).

## Unreleased

- Nothing yet.

## 0.0.4 - 2026-12-10

### Added

- M1 durable Compitas: SQLite control ledger and crash-safe leases,
  per-Compita FIFO inboxes, editable `AGENT.md` and model routes, host-verified
  artifact receipts and diffs, and the remote compute protocol v2.
- M2 trust and memory: approval modes and allow/block rules, execution
  receipts, a SQLite memory store with provenance and forget controls, and
  unified schedules and webhooks over the control ledger.
- M3 messaging shell: a four-pane app, synchronized Compita chat/computer/tasks/
  memory/setup views, rich thread cards, approvals and fallback details, and a
  daily composer with files, mentions, context tools and chat hygiene.
- M4 superpowers: shared goal rooms with a single lead and scoped handoffs,
  bounded playbooks and pinned run state, starter Compita templates, Save Chat
  routines, and guided free/local provider and connector setup.
- M5 native desktop: Tauri v2 supervision, tray and quick-capture integration,
  native approve/deny presence, optional WhatsApp/libsignal module separation,
  backup/restore, redacted diagnostics, delete-data controls and updater status.
- Isolated runs can use launcher `-port 0` and `gateway.port: 0`; the dashboard
  prints its bound address and the gateway records its actual port in the PID
  file, without rewriting the saved config.
- Voice calls with Gemini Live and GPT-Live, using Compa's existing chat agent
  for delegated work. The chat panel shows captions and task state, with mute,
  confirmed Stop task and independent End call controls. Voice settings selects
  the call target and limits, tests the connection and configures hands-free
  fallback. Calls save a collapsible text record, separate from agent history;
  deleting the chat removes it. Provider keys remain server-side.

- Hands-free sentence playback while replies stream, a persistent microphone
  with adaptive barge-in, explicit task cancellation on End, and an optional
  speech-to-text language (`voice.stt_language`).
- Web voice messages: record, review, send or cancel; play the original audio
  with its transcript, including after reopening the session. Failed or silent
  transcription keeps the recording without starting an agent turn. Deleting
  the session deletes its recordings.
- Optional Ogg Opus voice-note replies on WhatsApp, using the configured
  text-to-speech target (`voice.reply_to_voice_notes`). Other formats or a
  synthesis/upload failure fall back to text.
- Approval requests show as a card in the web chat, with Approve and Deny,
  instead of a message to answer with `/approve` or `/deny`. Other chats keep
  the message, which still works everywhere.
- Releases publish version-matched Compita and browser images for Linux amd64
  and arm64. A compute downloads a missing image before starting an isolated
  turn and shows pull progress or failure in the Compita's panel. Source builds
  keep using the images made by `make compita-images`.
- Automation triggers: n8n, Home Assistant, a script or any other tool can hand
  Compa a task. Create a token under Access & startup in the settings, then send
  the task to `POST /api/agent/turns` with that token. The task runs as a chat
  turn, approval rules apply as usual, and each token is rate limited and can be
  revoked.

### Changed

- A Stop button beside Send in the chat shows while Compa is working on a
  reply and stops the task, as typing `/stop` does.
- A "Try free models" button in the empty chat of a new install connects the
  free providers without leaving Chat, and says that other companies run them.
- A Help link at the bottom of the sidebar opens Compa's guide.
- The sidebar now shows Chat, Models, Channels, Voice and Settings; Compitas,
  Skill hub, Skills, Modules, Tools and Logs sit in one Advanced group that is
  closed at first and remembers when it is opened.
- On the Models page, OpenAI, Anthropic, Google Gemini, OpenRouter, Groq,
  Mistral AI and DeepSeek now come first among the providers that take an API
  key.
- The "Gateway restart required" notice now has a Restart gateway button and
  stays on screen for ten seconds.
- The setup page, opened without Compa's one-time link, now says where to get
  the link instead of showing a password form that could not work.
- Removing a Compita or another computer on the Compitas page now asks first,
  and says that a Compita's files stay on disk and its running work is not
  stopped.
- Browser recording uses shared AudioWorklet capture and PCM utilities instead
  of ScriptProcessorNode. Voice mode names are `push_to_talk` and `hands_free`;
  older `cascade` and `live` names remain accepted when loading settings.
- `/stop` cancels voice transcription/intake as well as a model turn, while
  preserving messages sent afterwards. Hands-free has no 90-second reply limit.
- Dictation fills the message box for editing instead of immediately sending.
  Browser spoken replies default on with text-to-speech (`voice.speak_replies`),
  and stop when recording starts or the owner presses Stop.
- Built on llmgw-core 0.0.3: Google Gemini models return structured output
  when a request asks for it, and Edge text-to-speech no longer asks for a
  base URL.
- Compita images default to a non-root user; Unix container turns still use the
  directory owner's UID/GID for private bind-mounted homes.
- The welcome tour's last button is now "Set up models" and opens the Models
  page instead of only closing the tour.
- On Models, **Try free providers** is the main button until a model is in Chat.
- After you connect a provider, the confirmation says the next step: add one of
  its models to Chat.
- Factory Reset moved out of the Save row into its own block at the bottom of
  the settings page.
- **Allow LAN Without Password** has a line that says what it does and that off
  is safer.
- The **Config** page is now called **Settings**, in the sidebar and in the
  guides.
- Launch at Login moved from the Devices settings to the Compa app card, beside
  the password and network access.
- The Settings page opens with the everyday settings only: password, Launch at
  Login and network access. A "Show advanced settings" switch, remembered in the
  browser, brings back the other groups, the automation tokens, the reset block
  and Raw Config.
- On the Settings page, the "Compa app" card shows its service port, network
  ranges, allowed hosts, proxies and remote-images choice only with "Show
  advanced settings" on.

### Removed

- The unused Discord-era voice orchestrator, audio-chunk/control bus APIs,
  voice-capability startup logging and pion RTP/WebRTC dependencies. Current
  web, WhatsApp and Slack transcription paths remain in the agent.

### Fixed

- Gateway readiness waits until its reload and shutdown controls are installed,
  so a ready gateway can be stopped immediately through its authenticated API.
- The Tools page no longer says that shell commands run in a sandbox. They run
  as your user account, starting in the workspace folder.
- The Compitas page scrolls, so its lower sections can be reached in a short
  window or on a phone.
- The Modules page scrolls when its content is taller than the window.

## 0.0.3 - 2026-10-13

### Added

- The agent can ask you questions with choices (the `ask_user` tool) and wait
  for your answer: the web chat shows the options (new `question.*` frames),
  other chats a numbered list you answer with option numbers, your own words or
  `/cancel`; an `answer_question` hook can answer for you. See
  [Questions](docs/use.md#questions).
- `compa-kernel model instances`, `add`, `update`, `remove`, `sync`,
  `catalogs` and `models` manage provider instances and their catalogs from
  the command line, with `--json`, as the Models page does; the API key is
  read from stdin only. See [CLI](docs/cli.md#model).
- `COMPA_DASHBOARD_PASSWORD_FILE` gives `compa` its first dashboard password
  from a file, such as a Docker secret, and `-allowed-hosts` or
  `COMPA_ALLOWED_HOSTS` the names it answers to, so a container needs no
  setup step. See [Run in a container](docs/install.md#run-in-a-container).

### Changed

- The skills page and `compa-kernel skills` list the built-in skills the
  agent loads: from beside the programs, or
  `COMPA_BUILTIN_SKILLS`, never the folder Compa was started in.
- The launcher's catalog responses give an empty `models` as `[]`, not `null`.

### Removed

- `sqlite3` from the container image. A skill that needs it, or other tools,
  can use an image built `FROM ghcr.io/kayiik/compa`.

## 0.0.2 - 2026-10-11

### Added

- Each release publishes the container image `ghcr.io/kayiik/compa`, for
  linux/amd64 and linux/arm64. See
  [Run in a container](docs/install.md#run-in-a-container).

### Removed

- The chat apps that were never built: Telegram, Discord, Feishu, WeChat,
  WeCom, DingTalk, Matrix, Delta Chat, LINE, OneBot, QQ, IRC, VK, MaixCam and
  MQTT. A config that lists them still loads; their entries are dropped.

## 0.0.1 - 2026-10-09

First release.

### Added

- Compa is a personal AI assistant that runs on your computer: a web app for
  everyday use, and a Go runtime you can embed. A program that embeds Compa can
  give the agent its own identity with the `AGENT.md` keys `name`,
  `description`, `memory` and `privateWorkspace`, and require tool calls with
  `requireTools: true`. See [Embed the Go runtime](docs/embedding.md).
- Compitas: agents that keep working beside Compa, each with its own workspace
  and chat, on this computer or on other machines you add, with an optional
  browser you can watch and take over. Give one a goal and it works until it is
  done or blocked; schedules and webhooks start work with nobody chatting, and
  it asks you before risky actions. They are off until you turn them on under
  **Agent** → **Compitas**. See [Compitas](docs/compitas.md).
- `compa-kernel agent -m … --events` prints what the turn does as it happens,
  as JSON lines: the answer as it is written, the tools used, then the whole
  answer. See [agent](docs/cli.md#agent).
- `compa-kernel compute` makes a machine serve Compitas for a Compa, and
  `make compita-images` builds the Docker images for container isolation.
- Chat apps: the web chat, WhatsApp and Slack, plus the Slack and Teams
  webhooks for notifications. Slack needs the app token (`xapp-`) as well as the
  bot token.
- WhatsApp is a linked device of your account: link it with **Link WhatsApp**
  on the WhatsApp page or `compa-kernel auth whatsapp`. Photos, voice notes,
  audio, video and documents up to 50 MB reach the agent. See
  [WhatsApp](docs/use.md#whatsapp).
- Compa answers only its owner: the accounts in a channel's **Allow From**, in
  direct messages. Group chats, rooms and threads are ignored. While **Allow
  From** is empty, your first message makes a pairing request to approve. See
  [Who Compa answers](docs/use.md#who-compa-answers).
- Results of scheduled jobs, heartbeat messages and approval requests also go
  to every enabled Slack and Teams webhook. See
  [Webhooks and notifications](docs/use.md#webhooks-and-notifications).
- The `message` tool sends to any chat on a connected channel by default;
  `tools.message.targets: "current_chat"` keeps it to the current chat.
- Clear chat errors when a provider wants payment, the conversation is longer
  than the model's context window, or the model can't take tools or images.
- Google Gemini replies stream as they're written.
- `COMPA_CHANNELS_<NAME>_ENABLED` turns a `channel_list` entry on or off, and
  `COMPA_CHANNELS_WEB_STREAMING_ENABLED` the web chat's streaming. See
  [Environment variables](docs/cli.md#environment-variables).
- `--json` on `compa-kernel model`, `model auto-free`, `model ping`,
  `model roster`, `auth login`, `auth logout` and `auth status`. See
  [JSON output](docs/cli.md#json-output).
- [Gateway interface](docs/gateway.md) documents how programs talk to the
  gateway, as protocol 1. The web chat sends `turn.start` and `turn.end`
  frames, and serves its session history at `/web/sessions`.
- Each release archive holds `THIRD_PARTY_NOTICES`, the licenses of the
  third-party code in the programs. The installers keep it with `LICENSE` and
  `NOTICE`: beside the programs on Windows, in `~/.local/share/doc/compa` on
  macOS and Linux. Every build links go.mau.fi/libsignal, which is GPL-3.0; see
  [NOTICE](NOTICE).
- Built with Go 1.26.9 and golang.org/x/net 0.60.0, which fix vulnerabilities
  in HTTP/2, `net/http`, `crypto/tls` and `os`, on llmgw-core, llm-provider-auth
  and llm-translate 0.0.1.
