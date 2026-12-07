# Gateway interface

`compa-kernel gateway` runs the agent and its chat channels. Programs that run
it, such as Compa's own launcher, talk to it over HTTP and a WebSocket. This
page describes that interface. Compa serves one person, and so does this
interface: every route that does something takes a token only that person's
programs have.

## Find the gateway

The gateway writes `.compa.pid` in Compa's folder (`~/.compa`, or
`COMPA_HOME`) when it starts, and removes it when it stops. Only your account
can read it. It's JSON:

| Field          | What it holds                                                       |
| -------------- | ------------------------------------------------------------------- |
| `pid`          | The gateway's process ID.                                           |
| `token`        | The control token for `/reload` and `/shutdown`, new at each start. |
| `version`      | Compa's version.                                                    |
| `protocol`     | The version of this interface.                                      |
| `host`, `port` | Where to connect: `http://<host>:<port>`.                           |

A gateway that crashed leaves the file behind, so check that `/health` answers
with the same `pid`. The address is `localhost:18790` unless `gateway.host` and
`gateway.port` in `config.json`, or `COMPA_GATEWAY_HOST` and
`COMPA_GATEWAY_PORT`, say otherwise; see [Ports](install.md#ports).

For an isolated run, `gateway.port: 0` lets the OS choose a port and keeps it
bound. Read the actual port from `.compa.pid`; the saved config stays at 0, and
the next start can choose a different port. The launcher also accepts `-port 0`
and prints its bound dashboard address. This avoids reserving and releasing a
port before either program starts.

## Versions

`protocol` goes up only when a change can break a program written against this
page: a route, frame or field removed, or its meaning changed. A new route,
frame, field or error code leaves it as it is, so ignore what you don't know.
The [CHANGELOG](../CHANGELOG.md) notes each change to this interface. What this
page doesn't describe can change without notice: other routes, the logs, and
the other files in Compa's folder.

This page describes protocol 1.

## Health and control

| Route            | Token   | Answer                                                                                                                                                                                |
| ---------------- | ------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `GET /health`    | none    | `200` with `status` `ok`, `uptime`, `pid` and `protocol`.                                                                                                                             |
| `GET /ready`     | none    | `200` with `status` `ready` once the gateway runs; `503` with `not ready` before that, or when one of `checks` fails. `config_digest` identifies the config the gateway applied last. |
| `POST /reload`   | control | Rereads the config from disk and applies it. `200` with `status` `reload triggered` once it's done, `500` with `error` when it failed.                                                |
| `POST /shutdown` | control | `202` with `status` `shutting down`, then the gateway stops.                                                                                                                          |

Send the control token as `Authorization: Bearer <token>`. A missing or wrong
token gets `401`, another method `405`, both with `error` in the JSON body.

## Automation bridge

The launcher exposes the public main-agent automation API at
`POST /api/agent/turns` and `GET /api/agent/turns/<turn_id>`; see
[Automation triggers](use.md#automation-triggers). Do not send external
requests to the gateway's `/internal/automation/turns` route. It is a
launcher-only bridge authenticated with the per-run control token from
`.compa.pid`, plus the launcher's trusted trigger-token ID.

The bridge immediately queues a normalized web-style inbound message. The
launcher handles optional long waits by polling it, rather than holding the
gateway's shared HTTP connection beyond its normal 30-second write timeout.
It marks the persisted user message `origin: automation:<token name>` and
derives its synthetic session from both the trigger-token ID and caller session
name. The agent treats the turn as owner-originated for normal policy, but
blocks slash commands and keeps the recorded owner chat for approvals and
questions.

## Web chat

The web chat channel serves the routes under `/web/`. It runs when
`channel_list.web` is enabled and has a `token`. Compa's launcher sets both;
`COMPA_CHANNELS_WEB_ENABLED=true` and `COMPA_CHANNELS_WEB_TOKEN` set them from
the environment. That token, not the control token, opens every `/web/` route,
in any of these forms:

- `Authorization: Bearer <token>`;
- a `Sec-WebSocket-Protocol` entry `token.<token>`, which the socket echoes;
- `?token=<token>`, only while `allow_token_query` is on in the channel's
  settings.

A missing or wrong token gets `401`.

### The socket

Open `ws://<host>:<port>/web/ws?session_id=<id>`. The id names the
conversation: the same id continues it, a new one starts another. Without one,
the gateway makes one up and doesn't tell you. Several sockets may open the
same session, and each gets all of its frames.

By default the socket takes a request with no `Origin` header, or one whose
host is the one the request was sent to; `allow_origins` lists the origins to
take instead (`*` for any). The gateway pings every 30 seconds (`ping_interval`) and
closes a socket that sends nothing, pongs included, for 60 (`read_timeout`). It
takes 100 sockets at most (`max_connections`); past that it answers `503`, or
closes the socket with code `1013`.

An inbound JSON frame is at most 32 MiB, including base64 and all attachments.

Each frame is a JSON object with `type`, an `id` and a `session_id` where they
apply, a `timestamp` in Unix milliseconds, and a `payload`.

You send:

| `type`            | Fields                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                 |
| ----------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `message.send`    | `id`: your id for the message. `payload.content`: the text. `payload.media`: images as `data:image/...;base64,` URLs: JPEG, PNG, GIF, WebP or BMP, 20 MiB each at most. `payload.voice`: one `data:audio/wav;base64,...` recording (16-bit mono/stereo PCM WAV, at most 8 MiB and five minutes). A voice message requires an `id` of at most 200 bytes. `payload.selection`: the model for this message, `instance-id/model-id` or a route's name. `payload.module`: a module to use. `session_id`: a session other than the socket's. |
| `question.answer` | `id`: your id for the frame. `payload.question_id`: the question. `payload.answers`: one `{"selected": [labels], "text": "..."}` per question, in order; each chooses option labels (one, unless the question is `multiple`), says something in `text`, or both.                                                                                                                                                                                                                                                                       |
| `question.cancel` | `id` and `payload.question_id`: cancels the question.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                  |
| `approval.answer` | `id`: your id for the frame. `payload.approval_id`: the approval. `payload.approve`: true to approve, false to deny.                                                                                                                                                                                                                                                                                                                                                                                                                   |
| `ping`            | `id`, which the `pong` repeats.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                        |

You get, with the `session_id` they belong to (except `error` and `pong`):

| `type`                        | Payload                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                 |
| ----------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `turn.start`                  | `request_id`: the `message.send` that started the turn. `request_ids`: every message it answers.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                        |
| `message.create`              | `message_id` and `content`. Where they apply: `kind` (`thought` for the model's reasoning; `tool_calls` for the tools it calls, listed in `tool_calls`), `placeholder: true` (a "Thinking..." stand-in, later edited or deleted), `model_name`, `selection`, `served_target`, `served_identity`, `attachments` (each with `type`, `url`, `filename` and `content_type`), and the token counts `context_usage` and `usage`.                                                                                                                                                                                                                                                                                                                                                                                              |
| `message.update`              | `message_id` and what changed. `content` is the whole text, not an addition.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                            |
| `message.delete`              | `message_id`.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                           |
| `message.transcript`          | `message_id`: the original voice message's client ID, `url`: its durable `/web/media/<id>` URL, `duration_ms`, and either `text` or `error` (`no_speech` or `failed`). Update the owner's recording bubble, not an assistant message. A failed transcription does not start a turn.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                     |
| `typing.start`, `typing.stop` | Nothing. Typing can stop before the turn ends.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                          |
| `question.create`             | `question_id`, `expires_at` (Unix milliseconds) and `questions`: each with `header`, `question`, `multiple` (when several options may be chosen) and `options`, each with `label`, `description` and `recommended` (on at most one).                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                    |
| `question.resolved`           | `question_id` and `outcome`: `answered`, `cancelled`, `expired` or `ended` (the turn ended first).                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                      |
| `approval.create`             | `approval_id`, `tool`, `summary`, `arguments` (the call's redacted arguments as JSON, shortened to 2 KB) and `expires_at` (Unix milliseconds).                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                          |
| `approval.resolved`           | `approval_id` and `outcome`: `answered`, `denied`, `expired` or `ended` (the turn ended first).                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                         |
| `turn.end`                    | `request_id`, `request_ids`, `status` (`completed`, `error` or `aborted`) and, for an error, `error`.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                   |
| `error`                       | `code`, `message`, and `request_id` when it's about a `message.send`. `invalid_media` and `empty_content` refuse that message; `invalid_message` and `unknown_type` refuse a frame that isn't one. `invalid_answer`, `question_not_waiting` and `forbidden` refuse a `question.answer` or `question.cancel`, with its `id` as `request_id`: `invalid_answer` when the answers don't fit the questions (an own-words `text` is at most 2000 characters), `question_not_waiting` when the question was answered, cancelled or expired. `invalid_answer`, `approval_not_waiting` and `forbidden` refuse an `approval.answer` the same way, when `approve` isn't true or false or the approval no longer waits. The web chat's token holder is its owner, so `forbidden` appears only if a sender check refuses the answer. |
| `pong`                        | The `id` of your `ping`.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                |

A turn is Compa answering: `turn.start` comes before its reply and `turn.end`
after all of it. A message sent while a turn runs joins it, or gets a turn of
its own right after. Either way, your message is answered once a `turn.end`
lists its `id` in `request_ids`. A command such as `/help` is answered without
a turn, with `message.create` alone.

When the agent [asks you questions](use.md#questions), the session gets a
`question.create` instead of a text message, while its turn waits. With no
socket of the session open, the question stays queued until that session
reconnects. Show the
options, and a field for the person's own words; send `question.answer` or
`question.cancel`. A wrong answer gets an `error` and the question keeps
waiting. Every socket of the session gets `question.resolved` when the
question stops waiting, however it ended: drop it then. A socket that opens the
session while a question waits gets its `question.create` again, with the same
`question_id`, never after that question's `question.resolved`. A
`message.send` also answers it, as text: option numbers or
words, as in a chat app. An approval works the same way: while its turn
waits, the session gets an `approval.create` instead of the "Reply /approve"
text message (text channels keep that message); send `approval.answer` with
`approve` true or false, or type `/approve <id>` or `/deny <id>`, which still
work everywhere. Every socket gets `approval.resolved` when it stops waiting,
however it ended, and a socket joining late gets its `approval.create` again.
These frames are additions to the protocol, so the
gateway protocol version doesn't change.

A recording's transcript and audio URL are also returned as `voice` metadata
on its user message in session history: `message_id`, `url`, `duration_ms`,
`transcript` and `error` where applicable. Audio survives gateway restarts and
turn cleanup; deleting the session deletes its recordings. `invalid_voice`
refuses a malformed, over-limit or unsupported recording before it reaches the
agent, with the original frame's ID as `request_id`.

Hands-free sends already-transcribed text with `payload.voice_text: true`.
The gateway treats that text as speech, not a slash command or an approval
answer, and saves its transcript as voice metadata without an audio URL.
Explicit screen controls, including End's `/stop`, send ordinary commands.

### Calls

`GET /web/call?session_id=<id>` upgrades a separate WebSocket with the same
owner token and origin policy as `/web/ws`. A second connection for the same
session is refused with `409`. The launcher proxies it on the dashboard origin;
provider endpoints and credentials stay in the gateway.

The first text frame is `call.start` with an optional payload of `language`,
`selection` (the reasoner model selection) and `module`. Microphone and playback
frames are binary mono PCM16 little-endian at 24 kHz. The gateway converts the
provider's sample rate, paces output in at most 20 ms chunks and flushes queued
playback on interruption. The browser's call playback queue is bounded to
150 ms. These bounds are protocol scheduling controls, not measured acoustic
latency guarantees.

| Direction         | Text frames                                                                                                                                                                                                                                              |
| ----------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Browser → gateway | `call.start`, `call.mute {muted}`, `call.stop_task {task_id}`, `call.end`, `ping`                                                                                                                                                                        |
| Gateway → browser | `call.started {call_id,session_id,provider,model}`, `call.state {state,muted?}`, `call.caption {speaker,text,start_ms,end_ms}`, `call.task {task_id,request,revision,status,stop_requested?}`, `call.flush`, `call.usage`, `call.ended`, `error`, `pong` |

Payloads use the existing `{type,session_id,payload,timestamp}` envelope. States
include connecting, listening, speaking, working and ended. A `call.task` status
is running, steered, waiting_approval, waiting_answer, done, failed or stopped.
Queued cancellation is acknowledged before stopped is reported. Ending voice
does not submit `/stop` or change a running task's status.

`call.ended` reports `reason`, `duration_s`, `usage_s`, `confirmed`, `fallback`
(`none` or `hands_free`) and a safe message/error code where applicable.
`record_failed` says the call transcript could not be stored. A lost/expired
close acknowledgement is unconfirmed, rather than a successful hangup.

GPT-Live voice usage is a cumulative seconds snapshot. Gemini `call.usage`
uses `unit: tokens` with a `tokens` snapshot; it is not converted into billable
voice seconds or added across snapshots. Google confirms transport closure
through a normal peer WebSocket close, without promising final billing usage.

`POST /web/call/test` is an authenticated 10-second setup/close probe used by the
launcher's `POST /api/voice/call/test`. It returns only success or normalized
auth/quota/network/provider errors. Voice settings GET/PUT accepts `call` with
target, voice, language, max_minutes, idle_seconds, fallback and protocol;
older clients omitting it preserve the saved call configuration.

Call records appear in session detail as an assistant item with `kind: call`
and a `call` object containing ID, start/end, duration/usage, captions and task
IDs. They are stored below the selected workspace's `sessions/calls`, separate
from the agent's JSONL history. A call-only session is listable too. Deleting
the session fences a late closing call from recreating its transcript.

### Files

An attachment's `url` is `/web/media/<id>`: `GET` or `HEAD` it with the token.
Common image types (PNG, JPEG, GIF, WebP, BMP, AVIF) come with
`Content-Disposition: inline`, anything else as `attachment`. An id lasts about 30 minutes
(`tools.media_cleanup.max_age_minutes`), and not past a restart or a reload;
after that, `404`.

### History

| Route                                 | Answer                                                                                                                                                                                                                                                                                                                             |
| ------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `GET /web/sessions?offset=0&limit=20` | The sessions, most recently updated first, each with `id`, `title`, `preview`, `message_count`, `created` and `updated`.                                                                                                                                                                                                           |
| `GET /web/sessions/<id>`              | One session: `id`, `messages`, `summary`, `created` and `updated`; `404` when it has nothing to show. Each message has `role` (`user` or `assistant`) and `content` and, where they apply, `kind`, `created_at`, `model_name`, `requested_selection`, `served_target`, `served_identity`, `media`, `attachments` and `tool_calls`. |

The id is the one the socket opened with, in any case. Methods other than `GET`
and `HEAD` get `405`.
