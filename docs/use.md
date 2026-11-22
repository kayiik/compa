# Use Compa

Compa's web UI is at http://localhost:18800. The sidebar has **Chat**,
**Models** and **Channels**; under **Agent**, **Skill hub**, **Skills**,
**Modules**, **Compitas** and **Tools**; under **Services**, **Settings**,
**Voice** and **Logs**.

Settings written like `tools.approval` are keys in `~/.compa/config.json`,
which **Settings** → **Raw Config** edits.

The **Settings** page opens with the everyday settings. Turn on **Show
advanced settings** there to see the rest: everything else this guide names
under **Settings**, and **Raw Config**.

## Password

The first time, Compa asks you to set a password of at least 8 characters. Only
the setup link Compa opens, or prints when it runs in a terminal, can set it;
if you closed the page, choose **Open Console** in the tray menu. When Compa
opens your browser itself, it signs you in. Restarting Compa signs every
browser out.

- Change it: **Settings** → **Compa app** → **Login Password**.
- Sign out every browser: the sign-out button in the top bar → **Sign out
  everywhere**.
- Forgot it: see [Troubleshooting](troubleshooting.md#forgot-the-password).

## Models

Compa needs at least one model. On **Models** → **Providers**:

- **Try free providers** (under **Models in Chat**) tests the free providers
  that need no key, such as Kilo Code, LLM7.io and Pollinations.ai, and adds
  those that answer. They are third-party services: what you send goes to them,
  and they can be busy or stop answering.
- **API key:** pick a provider such as OpenAI, Anthropic, Google Gemini,
  OpenRouter, Groq or Mistral AI, paste your key and press **Connect
  provider**.
- **Local & self-hosted:** Ollama, LM Studio or LocalAI. Start the server, pick
  its card, check the address and connect.
- **Custom OpenAI-compatible** or **Custom Anthropic-compatible:** any other
  server that speaks one of those APIs.
- **Extension:** a separate app on your computer that serves more providers.
  Under **Extension**, press **Connect** and enter the app's address and its
  shared secret. Its providers then appear as cards, where you **Sign in** or
  **Paste token**.

Open a connected card to **Add to Chat** its models, **Test connection**,
**Refresh models**, **Edit** or **Remove** it. **Advanced options** on a
connection set its proxy, request timeout, rate limit, thinking level and
more.

**Default model.** The default model answers every chat that doesn't pick one.
Set it with **Set as default** next to a model or a route. The first model you
add to Chat becomes the default if none is set.

**Routes.** A route is an ordered list of models: when one fails, the next one
answers. On **Models & Routes**, press **Add route**, add models and order
them. A route can be the default model.

## Chat

- **New Chat** starts a conversation; **History** reopens or deletes earlier
  ones.
- The menu at the top picks this chat's model. The **Module** menu points the
  agent at an installed module.
- Attach images with **Add images**, or drop or paste them.
- **Reasoning and tool calls** shows or hides the model's reasoning and the
  tools it called.
- Enter sends; Shift + Enter starts a new line.

### Tools and the workspace

Compa reads, writes and edits files, runs shell commands, searches the web and
reads pages, schedules reminders and recurring jobs, and finds and installs
skills. Scheduled jobs run while Compa runs. The **Tools** page turns each tool
on or off.

File tools work in the workspace, `~/.compa/workspace` by default (**Settings** →
**Agent** → **Workspace Directory**). With **Restrict to Workspace** on, the
default, they refuse paths outside it, except Compa's attachment and skill
folders and the paths `tools.allow_read_paths` and `tools.allow_write_paths`
match (regular expressions on the full path). Commands start in the workspace
and run as your user account: the restriction is a guard, not a sandbox.
**Settings** → **Run Commands** controls commands.

### Automation triggers

An external service can start a turn with your main agent without sharing the
dashboard password or gateway control token. In **Settings** → **Access & startup**
→ **Automation triggers**, create a named token and save it immediately: Compa
shows the raw value once, stores only its hash, and cannot recover it later.
Revoke a token there when a service no longer needs access.

Send a trigger to the launcher, not directly to the gateway:

```sh
curl -X POST http://localhost:18800/api/agent/turns \
  -H "Authorization: Bearer $COMPA_AUTOMATION_TOKEN" \
  -H "Content-Type: application/json" \
  -d '{
    "session": "nightly-report",
    "message": "Summarize yesterday's sales and flag anomalies.",
    "wait_seconds": 30
  }'
```

`session` is your opaque, stable name for the conversation within that trigger
token. Compa keeps each token in its own automation-only namespace, so tokens
and browser chats cannot share conversation state by choosing the same name.
`message` is required. `wait_seconds` is optional, from 0 to 300: omit it or
use 0 to receive `202` and a queued turn ID right away; a positive value waits
until the turn ends, needs approval/input, or that many seconds pass.

A completed wait answers `200` with `turn_id`, `status` and `reply`. A queued
or timed-out wait answers `202` with `turn_id` and its current `status`. Poll
the same token when needed:

```sh
curl http://localhost:18800/api/agent/turns/<turn_id> \
  -H "Authorization: Bearer $COMPA_AUTOMATION_TOKEN"
```

Only the token that started a turn can poll it. States include `queued`,
`running`, `waiting_approval`, `waiting_input`, `completed`, `failed` and
`aborted`. A waiting response says that it is waiting in your normal owner
chat. Automation never approves a tool call itself, cannot run slash commands,
and does not replace the chat where Compa asks you for approvals or questions.
Automation-originated messages stay in the selected session history with their
token name shown as the source.

Treat a trigger token like a password: keep it out of source control, URLs and
logs. When exposing the launcher beyond localhost, use the same HTTPS and
network-access precautions as [LAN access](install.md#lan-access).

The `message` tool sends to any chat on a connected channel, not only the one
the agent is answering: for example, a WhatsApp contact, from your account. To
keep it to the current chat, set **Send To** on its card on the **Tools** page
to **Current chat** (`tools.message.targets: "current_chat"`). To be asked
first, add an `ask` rule for `message` (see [Approvals](#approvals)).

### MCP servers

MCP servers add tools from other programs. Turn on **Settings** → **MCP** →
**Enable MCP** and add a server there, or run
[`compa-kernel mcp add`](cli.md#mcp). A new or changed server starts when the
gateway restarts. Two settings are only in `config.json` and on the command
line:

- `trusted` (off by default): Compa believes the server's tool annotations,
  such as read-only, so [approval rules](#approvals) can match them.
- `cwd`: the folder a stdio server starts in; by default, the workspace.

The agent sees a server's tools as `mcp_<server>_<tool>`. A call fails after 5
minutes; `tools.mcp.call_timeout_seconds`, or a server's own
`call_timeout_seconds`, changes that.

### Approvals

`tools.approval` decides each tool call: run it, ask you, refuse it, or hide
the tool from the agent. The defaults:

```json
"approval": {
  "default": "allow",
  "rules": [
    {"source": "module:*", "hints": ["cost_unknown", "network", "external_writes"], "action": "ask"},
    {"tool": "install_skill", "action": "ask"}
  ]
}
```

Compa asks before a module capability that may cost money, use the network or
write outside your computer, and before it installs a skill. The first
matching rule decides; a call no rule matches gets `default`. A rule matches
when all the fields it sets match:

| Field    | Matches                                                                                                                                          |
| -------- | ------------------------------------------------------------------------------------------------------------------------------------------------ |
| `tool`   | The tool's name, such as `exec` or `install_skill`.                                                                                              |
| `source` | `builtin`, `mcp:<server>` or `module:<id>`.                                                                                                      |
| `origin` | Any of `web` (browser chat), `cli` (`compa-kernel agent`), `chat` (chat apps) and `cron` (scheduled jobs and the heartbeat).                     |
| `hints`  | MCP tool annotations (`read_only`, `destructive`, `idempotent`, `open_world`) and module effects (`cost_unknown`, `network`, `external_writes`). |

`tool` and `source` take `*` and `?` wildcards. Annotations count only from a
`trusted` server; other servers' tools count as `destructive` and
`open_world`.

`action` is `allow`, `ask`, `deny` or `hide` (the agent isn't offered the
tool). For `ask`, Compa posts the request in a chat, and waits up to 10
minutes. In the web chat it shows as a card naming the tool and what it wants
to do, with the call's arguments behind Details: approve or deny it there. In
other chats it arrives as text, such as ``Approve running:
`df -h`? Reply /approve k7m2qp or /deny k7m2qp``. A request from your message
is asked in that chat; one from a scheduled job or
the heartbeat in the chat you last wrote to Compa from. A copy also goes to
the enabled webhooks, but you answer in your chat. Interactive
`compa-kernel agent` asks in the terminal. If Compa restarts while it waits
for you, your chat is told the request was cancelled.

**Settings** → **Approvals** edits the rules; saving applies them at once. A
`rules` list you write replaces the defaults, so keep the ones you want:

```json
"rules": [
  {"tool": "exec", "origin": ["chat", "cron"], "action": "ask"},
  {"source": "mcp:github", "origin": ["chat"], "action": "hide"},
  {"source": "module:*", "hints": ["cost_unknown", "network", "external_writes"], "action": "ask"},
  {"tool": "install_skill", "action": "ask"}
]
```

### Questions

When the agent needs your decision, it can ask you, with the `ask_user` tool:
one to four questions, each with two to six options (one may be marked
recommended), some letting you pick several. The questions have to fit in one
chat message; the agent is told to shorten them otherwise. You can always
answer in your own words instead, or cancel. The turn waits for your answer,
up to 30 minutes; the agent is told if you cancelled or didn't answer. It is
told to look things up before asking and to offer only real answers: an option
such as "Cancel", "Other" or "Provide the ID" is refused, since cancelling
and answering in your own words are built in.

The questions go where an approval would: the chat of your message, or for a
scheduled job the chat you last wrote to Compa from (with none, the agent is
told it can't ask). Only you, the owner, can answer. One question waits per
chat at a time (per thread, on Slack); the agent is told to wait if it asks
another there. In the web chat, questions stay queued if no tab of that session
is open and appear when you reconnect. They still expire normally if nobody
answers.

The web chat shows the options to pick from. Slack, WhatsApp and the terminal
get a numbered list:

```text
Compa has 2 questions:

1) Color: Which color should the button be? (choose one or more)
   1. Red - Warm and loud
   2. Blue (recommended) - Calm
   3. Green - Fresh

2) Size: How big?
   1. Small - Fits in
   2. Large - Stands out

Reply with one line per question, or the answers separated by ";" (e.g. 2; 1,3; my own words): option numbers or your own words. Or /cancel.
```

Your next message in that chat answers: `2`, `1,3` for several, or your own
words; with several questions, one line each or `2; 1,3`. `/cancel` cancels.
Numbers that aren't all listed options, such as `2024`, count as your own
words. An answer that doesn't fit, such as two options for a question that
takes one, or own words over 2000 characters, gets a hint and the question
keeps waiting. Other commands, such as `/stop`, work as usual; text that
starts with `/` but isn't a command, such as `/var/log`, is an answer.
Answer in text: a voice message isn't taken for an answer, and the question
keeps waiting. A message you sent before the question was asked, still
waiting its turn, isn't taken for the answer either.

`ask_user` itself is never asked about. To keep the agent from asking, hide it:
`{"tool": "ask_user", "action": "hide"}`.

## Voice

On **Voice**, choose a **Speech-to-text model** and a **Text-to-speech
model** from your connected providers, turn on **Enable voice**, pick
**Push-to-talk** or **Hands-free**, and save. Your recordings and the replies
to be spoken go to those providers.

In Chat, **Record voice message** records audio for you to review. Press
**Stop and review**, then **Send recording**, or **Cancel** to discard it.
The sent message keeps an audio player and its transcript. Recordings are at
most 8 MiB and five minutes; the current WAV recorder stops at 4 minutes
22 seconds to stay within the size limit. Compa transcribes with your chosen
speech-to-text model before answering. If transcription fails or hears no
speech, the audio stays playable and no agent turn starts. Recordings and
transcripts stay with the chat until you delete that session.

**Dictate into message**, beside the image attachment control, puts spoken
words in the text box without sending. Edit them and press **Send message**.
Without a speech-to-text target, **Set up voice** takes you to Voice settings.

**Spoken replies** reads new replies in this tab when text-to-speech is set;
it defaults on (`voice.speak_replies`). **Stop spoken reply** stops playback,
and starting either recording control stops it too. The composer toggle changes
playback for the open tab; Voice settings saves its default.

Hands-free keeps the microphone open while Compa works and speaks. It starts
reading complete sentences while the reply is still being written. Speaking
over a reply stops its audio and queued sentences; your new utterance goes to
the same chat as steering. **End hands-free** stops capture/playback and sends
`/stop` for the chat's active task. There is no 90-second reply cutoff. If Chat
is disconnected and the Stop request cannot be sent, the UI says so.

Capture requests browser echo cancellation, noise suppression and automatic
gain control. **Spoken language** in Voice settings optionally fixes the
transcription language (`voice.stt_language`, for example `en` or `pt`); leave
it blank for automatic detection. Settings save `push_to_talk` and `hands_free`
as mode names; older `cascade` and `live` configurations still load.

Voice notes from WhatsApp are transcribed too. To answer them with audio, enable
**Reply to WhatsApp voice notes with audio** (`voice.reply_to_voice_notes`, off
by default). This needs a text-to-speech target returning Ogg Opus; any other
format, synthesis failure or upload failure falls back to text. Typed messages,
approvals and other control messages keep their text replies.

### Calls

Calls use a realtime voice model while the normal chat agent does the work.
On **Voice** → **Calls**, choose a connected Gemini or OpenAI provider and
enter its Live model ID. For example, a Gemini native-audio model can use voice
`Puck`; the model and voice must be supported by your account. Calls are
configured independently of speech-to-text and text-to-speech. Leave **Call
provider** at **Calls off** to hide the Call button.

Save the settings. **Test connection** saves them and opens and closes a short
provider session; it uses that provider's quota/billing. **Call limits and
fallback** sets the maximum duration (30 minutes by default), idle timeout
(120 seconds), failure behavior and an explicit protocol override for custom
endpoints. A chat model is still needed for delegated work.

In Chat, press **Call**. Allow microphone access and wait for **Listening**.
The panel shows both speakers' captions and actual task status; delegated
requests and the agent's replies appear in the same conversation.

- **Mute / Unmute**, or Space outside an input/control, gates your microphone.
- **Stop task** asks for confirmation and stops the chat task; it stays
  **Stopping…** until the gateway acknowledges the cancellation.
- **End call**, or Escape outside a dialog/input, closes voice. Any independent
  running task continues in the chat.
- Tool approvals remain on their chat cards. Spoken approval never authorizes
  a tool. Questions can be answered by voice or on their card.

If configured, a provider failure switches to hands-free when both dictation
and spoken replies are available. A muted microphone stays muted: starting
hands-free then requires **Unmute and start hands-free**. Voice-only mode
handoffs do not cancel independent work. Failed starts keep their cause visible
so you can check permission, devices, provider credentials or quota and retry.

After the call, a collapsed **Call · duration** item holds its captions. Calls
store no audio. Their records are separate from agent history and are removed
when you delete the chat, including when a call is still finishing. Changing
chats ends the old call; it cannot reconnect or replay tasks in the new one.

## Channels

Talk to Compa from outside the browser:

- **Web chat:** the **Chat** page. No setup.
- **WhatsApp:** Compa is a linked device of your account.
- **Slack:** a Slack app's bot that you message directly.
- **Slack webhook** and **Teams webhook:** send only, for notifications.

On **Channels**, pick one, fill in its fields, turn on **Enable channel** and
save. If Compa says **Gateway restart required**, choose **Restart gateway**
in the status menu at the top.

### Who Compa answers

Compa answers only you: the accounts in a channel's **Allow From**, in direct
messages. It ignores group chats, rooms and threads.

To add your account, leave **Allow From** empty and message the bot. Compa
doesn't answer; your account shows under **Pairing Requests** on the channel's
page (at most 3 requests, kept 1 hour). **Approve** makes it the only entry in
**Allow From**. After that, Compa ignores everyone else. To add another account
of your own, edit **Allow From**.

Whoever can write from an account in **Allow From** can use Compa and its
tools, including commands (**Settings** → **Run Commands** → **Allow Remote
Commands**, on by default). To be asked first, add an `ask` rule for `exec`
from `chat`.

### WhatsApp

Link your account in either way:

- On **Channels** → **WhatsApp**, press **Link WhatsApp** and scan the QR code.
- In a terminal, run `compa-kernel auth whatsapp`, scan the QR code, then
  restart the gateway.

To scan, in WhatsApp on your phone choose **Settings** → **Linked devices** →
**Link a device**.

Compa answers your "message yourself" chat. If you link it to a separate
number, it also answers the numbers in **Allow From**, written like
`15550003333`. Your own messages in other chats are never taken as
instructions. Photos, voice notes, audio, video and documents up to 50 MB reach
the agent; replies are text. Until an account is linked, the channel stays
idle and the log says so.

### Slack

Compa uses Socket Mode, so it needs no public address. It needs both tokens
from your Slack app:

- **Bot Token**, starting with `xoxb-`.
- **App Token**, starting with `xapp-`, with the `connections:write` scope.

Message the bot directly, then approve yourself under **Pairing Requests**.

### Webhooks and notifications

Results of scheduled jobs, heartbeat messages and approval requests go to your
chat, and a copy goes to every enabled Slack or Teams webhook. Add a webhook in
`config.json` under `channel_list`, with an `https` URL as its `default`
target:

```json
"slack_webhook": {
  "enabled": true,
  "type": "slack_webhook",
  "settings": {
    "webhooks": {
      "default": { "webhook_url": "https://hooks.slack.com/services/..." }
    }
  }
}
```

For Teams, use `teams_webhook` and a Teams workflow webhook URL.

## Compitas

Compitas are agents that keep running beside Compa, each with its own workspace
and chat, on this computer or on other machines you add. Give one a goal and it
works on it until it is done. They are off until you turn them on under
**Agent** → **Compitas**. See [Compitas](compitas.md).

## Skills and modules

**Skills** are instructions for particular tasks. **Skill hub** searches
registries (ClawHub and GitHub by default) and installs skills; read a skill
before you install it. It also lists local guidance that ships with Compa. New
workspaces do not include the optional **Hardware guidance** skill: in **Skill
hub**, choose **Install locally** to copy its Sipeed I2C/SPI guidance without a
registry or network request. That only installs instructions. It does not turn
on **I2C**, **SPI**, or **Serial** on **Tools**, or **Devices** under **Settings**;
enable only the hardware access you intend to use. **Skills** lists the
installed ones; **Import Skill** adds a Markdown or ZIP file up to 1 MB. The
agent can find and install skills itself, after asking you.

**Modules** are separate programs that add capabilities. On **Modules**, enter
a module program's path and press **Install**, or put it in `~/.compa/modules`
and press **Refresh**. A capability the approval policy asks about runs only
after **Approve and run**, `/approve` in chat, or
`compa-kernel module-invoke --approve`.

## Logs

**Logs** shows the gateway's recent output. Log files:
[Where the logs are](troubleshooting.md#where-the-logs-are).
