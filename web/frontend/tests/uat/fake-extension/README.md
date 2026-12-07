# Public extension UAT fixture

The UAT harness builds this Go command from Compa's module. No private checkout,
provider account or credential is required. It advertises keyless chat, pasted
token, manual sign-in and speech-only providers over the real extension protocol.
Chat forwards only to the harness's literal loopback HTTP origin; redirects,
environment proxies and provider credentials are not forwarded. The harness
supplies the deterministic streaming/tool-call upstream. Audio is a short silent
WAV, not an external speech service.

`-port 0` keeps the OS-selected listener open and prints
`UAT_EXTENSION_URL=http://127.0.0.1:<port>` after binding. `-secret` is an
ephemeral harness secret. All requests require it. The token/sign-in values are
public fixture constants (`uat-pasted-token`, `uat-code`), never real accounts.

Run `go test ./web/frontend/tests/uat/fake-extension` at the repository root for
the independent protocol/credential/egress checks. `pnpm run test:uat` builds and
starts the fixture automatically. Set `COMPA_UAT_EXTENSION_KIT` to an explicit
private kit directory to test that daemon instead; an invalid supplied kit fails
the run rather than silently skipping extension coverage.
