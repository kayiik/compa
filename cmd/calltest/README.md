# Local call measurement driver

`calltest` drives the gateway's `/web/call` protocol from mono PCM16 WAV files
at 16 or 24 kHz. It is a development tool; release builds do not include it.

```text
go run ./cmd/calltest -url "ws://127.0.0.1:18790/web/call?session_id=spike-1" -token-file /path/to/channel-token -wav /path/to/request-1.wav -wav /path/to/request-2.wav -out /path/to/new-private-output -timeout 2m -settle 2s
```

Use the running gateway's port and private web-channel token. Alternatively set
`COMPA_CALLTEST_TOKEN` in the invoking process. The URL contains no credential.
Inputs are checked before connecting. The configured `voice.call` target and
the normal visible chat's reasoner handle the call.

The driver waits for `call.started`, sends 20 ms PCM frames in realtime and
inserts the requested silence after each WAV. It asks to end after the final
silence and requires confirmed provider finalization. The default deadline is
two minutes. The output directory must have fresh output filenames:

- `events.jsonl`: captions, task/state/usage events, receipt timestamps, input
  audio end markers and first-audio/result timing markers;
- `assistant.wav`: received 24 kHz mono PCM16 audio with a finalized WAV header;
- stdout: a compact elapsed-millisecond/event table.

Output is explicitly requested, private development data outside Compa's session
storage. The driver does not turn provider storage on. For a paid spike, first
set the agreed model/budget and use a bounded synthetic recording set; the unit
test uses only the in-memory fake talker and a local gateway-protocol server.
