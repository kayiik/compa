# ADR: Tauri v2 Native Desktop Shell

- **Status:** Accepted for the Compa Next implementation.
- **Context:** Compa needs native OS presence, a real desktop window, global quick capture, actionable approval notifications, and native file drag-and-drop while preserving HTTP, Docker, and headless operation.
- **Decision:** `compa-desktop` is a Tauri v2 shell that supervises `compa-kernel`. The React 19 frontend is served over loopback and reused unchanged across desktop and web modes. `compa-kernel` remains the authority for agent turns, policy, storage, and compute brokerage.
- **Lifecycle:** Tauri owns the OS window, tray, global hotkey, notifications, native drag-and-drop, and a bounded kernel supervisor. The kernel owns SQLite, objective state, deliveries, approvals, models, routines, and remote computes.
- **Compatibility:** The server and CLI continue to expose the same HTTP/WebSocket surfaces and remain usable without Tauri. `pkg/agent` stays embeddable and has no internal shell or desktop imports.
- **Licensing:** Core desktop, kernel, web, and server binaries must not contain GPL-3.0 packages. WhatsApp/libsignal is isolated behind the optional detached channel module.
- **Consequences:** Native binaries remain smaller than Electron; crash recovery restarts only the supervised kernel; loopback UI state is never a second source of truth.
