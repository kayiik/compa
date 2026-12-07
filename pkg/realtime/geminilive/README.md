# Gemini Live adapter

This adapter uses Gemini Developer API `BidiGenerateContent` with server-side
`x-goog-api-key` authentication. The call target's model and voice are explicit.
Input is mono PCM16 at 16 kHz; output is mono PCM16 at 24 kHz.

The model sees one non-blocking function: `delegate(request)`. Compa performs
the actual work and enforces approvals. Streaming function responses use:

- quiet notes: `scheduling: SILENT`, `willContinue: true`;
- commentary: `scheduling: WHEN_IDLE`, `willContinue: true`;
- final/superseded delegation completion: `SILENT`, `willContinue: false`.

Provider cancellation retires the function ID without cancelling work Compa
already owns. Results for retired IDs can be relayed as quoted reference content.
Only input/output transcription becomes captions; model-turn text/thought parts
are excluded. Mute gates outgoing audio locally and sends `audioStreamEnd`.

Google token snapshots are reported separately from voice-duration billing.
A normal peer WebSocket close confirms transport closure, not final billing
usage. Loss or timeout remains unconfirmed. Session resumption/storage is not
enabled by this adapter.

Fixture tests open only local servers. The explicitly opted-in live test uses
`COMPA_TEST_GEMINI_KEY` and `COMPA_TEST_GEMINI_APPROVED=1`, with a 30-second bound.

Protocol references: [Google Go SDK](https://github.com/googleapis/go-genai/blob/main/live.go),
[wire types](https://github.com/googleapis/go-genai/blob/main/types.go), and the
[official async-tools cookbook](https://github.com/google-gemini/cookbook/blob/main/quickstarts/Get_started_LiveAPI_tools.ipynb).
