# ADR: SQLite Control Ledger

- **Status:** Accepted for the Compa Next implementation.
- **Context:** Compita objectives, deliveries, artifact receipts, memory, routines, and remote-worker results must survive process and machine restarts without duplicating writes or losing settlement state.
- **Decision:** `compa-kernel` uses a versioned `~/.compa/control.db` SQLite database implemented with `modernc.org/sqlite`. This ledger is outside every Compita mount and owns control-plane state for the kernel.
- **Identity:** Durable task state carries `delivery_id`, `idempotency_key`, `attempt_id`, monotonic `generation`, and `lease_until`. One active turn is allowed per Compita, with bounded parallel turns across different Compitas.
- **Settlement:** State transitions follow `queued -> claimed -> policy_checked -> running -> completion_claimed -> process_settled -> verified -> terminal`. The kernel reconciles stale generations and remote-worker receipts before replay or finalization.
- **Artifacts:** Host-verified file writes carry opaque receipt IDs, workspace-relative paths, revision numbers, SHA-256 digests, and preview bounds. Symlink and junction escapes are forbidden.
- **Memory:** SQLite FTS and a human-readable `MEMORY.md` projection preserve scope and provenance. Temporary chats write no memory rows.
- **Migration:** Existing active `objective.json` state migrates once into the ledger. After migration, legacy objective files are projections rather than control authority.
