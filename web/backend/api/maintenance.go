package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/kayiik/compa/pkg/config"
	"github.com/kayiik/compa/pkg/logger"
	"github.com/kayiik/compa/pkg/maintenance"
	ppid "github.com/kayiik/compa/pkg/pid"
)

type desktopMaintenanceBackupRequest struct {
	Destination string `json:"destination,omitempty"`
}

type desktopMaintenanceRestoreRequest struct {
	Archive string `json:"archive"`
}

type desktopMaintenanceExportRequest struct {
	Destination string `json:"destination,omitempty"`
}

type desktopMaintenanceDeleteRequest struct {
	Confirm string `json:"confirm,omitempty"`
}

func (h *Handler) registerMaintenanceRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/desktop/backup", h.handleDesktopBackup)
	mux.HandleFunc("POST /api/desktop/restore", h.handleDesktopRestore)
	mux.HandleFunc("POST /api/desktop/diagnostics/preview", h.handleDesktopDiagnosticsPreview)
	mux.HandleFunc("POST /api/desktop/diagnostics/export", h.handleDesktopDiagnosticsExport)
	mux.HandleFunc("POST /api/desktop/delete-data", h.handleDesktopDeleteData)
}

func (h *Handler) handleDesktopBackup(w http.ResponseWriter, r *http.Request) {
	var req desktopMaintenanceBackupRequest
	if err := decodeJSONBody(r, &req); err != nil && !isEmptyJSONBody(err) {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	destination, err := h.maintenanceDestination(req.Destination)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	result, err := maintenance.CreateBackup(config.GetHome(), destination)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"status": "ok",
		"path":   result.Path,
		"sha256": result.SHA256,
		"bytes":  result.Bytes,
		"files":  result.Files,
	})
}

func (h *Handler) handleDesktopRestore(w http.ResponseWriter, r *http.Request) {
	var req desktopMaintenanceRestoreRequest
	if err := decodeJSONBody(r, &req); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	archive := strings.TrimSpace(req.Archive)
	if archive == "" {
		writeJSONError(w, http.StatusBadRequest, "archive is required")
		return
	}
	absolute, err := filepath.Abs(archive)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	if info, err := os.Stat(absolute); err != nil || info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		writeJSONError(w, http.StatusBadRequest, "archive must name a regular file")
		return
	}
	restarted, err := h.runGatewayMaintenanceOperation(func() error {
		result, err := maintenance.RestoreBackup(config.GetHome(), absolute)
		if err != nil {
			return err
		}
		_ = result
		return nil
	})
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	response := h.maintenanceResponse(r)
	response["status"] = "ok"
	response["gateway_restarted"] = restarted
	writeJSON(w, http.StatusOK, response)
}

func (h *Handler) handleDesktopDiagnosticsPreview(w http.ResponseWriter, r *http.Request) {
	result, err := maintenance.PreviewDiagnostics(config.GetHome())
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": "ok", "preview": result})
}

func (h *Handler) handleDesktopDiagnosticsExport(w http.ResponseWriter, r *http.Request) {
	var req desktopMaintenanceExportRequest
	if err := decodeJSONBody(r, &req); err != nil && !isEmptyJSONBody(err) {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	destination, err := h.maintenanceDestination(req.Destination)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	result, err := maintenance.CreateDiagnosticsBundle(config.GetHome(), destination)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"status": "ok", "path": result.Path, "sha256": result.SHA256,
		"bytes": result.Bytes, "files": result.Files,
	})
}

func (h *Handler) handleDesktopDeleteData(w http.ResponseWriter, r *http.Request) {
	var req desktopMaintenanceDeleteRequest
	if err := decodeJSONBody(r, &req); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	if req.Confirm != "DELETE" {
		writeJSONError(w, http.StatusBadRequest, "confirm must be DELETE")
		return
	}
	restarted, err := h.runGatewayMaintenanceOperation(func() error {
		return maintenance.DeleteOwnedData(config.GetHome())
	})
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	response := h.maintenanceResponse(r)
	response["status"] = "ok"
	response["deleted_at"] = time.Now().UTC().Format(time.RFC3339)
	response["gateway_restarted"] = restarted
	writeJSON(w, http.StatusOK, response)
}

func (h *Handler) maintenanceResponse(r *http.Request) map[string]any {
	response := map[string]any{}
	if h.maintenancePasswordStore == nil {
		return response
	}
	initialized, err := h.maintenancePasswordStore.IsInitialized(r.Context())
	if err != nil {
		return response
	}
	response["initialized"] = initialized
	if !initialized {
		response["setup_required"] = true
		response["setup_token"] = h.maintenanceSetupToken
	}
	return response
}

func (h *Handler) closeMaintenanceHandles() {
	logger.DisableFileLogging()
	_ = logger.ClosePanicLog()
	if h.maintenanceClose != nil {
		h.maintenanceClose()
	}
}

func (h *Handler) reopenMaintenanceHandles() error {
	if h.maintenanceReopen == nil {
		return nil
	}
	return h.maintenanceReopen()
}

// runGatewayMaintenanceOperation holds the gateway lifecycle lock through the
// destructive operation, stops the tracked or attached gateway, and restarts
// it afterwards. It deliberately never sets the sticky gateway.shutdown flag.
func (h *Handler) runGatewayMaintenanceOperation(operation func() error) (bool, error) {
	gatewayLifecycleMu.Lock()
	defer gatewayLifecycleMu.Unlock()

	gateway.mu.Lock()
	gateway.shutdown = false
	gateway.crashRestarts = nil
	gateway.mu.Unlock()

	wasRunning := false
	gateway.mu.Lock()
	tracked := gateway.cmd
	gateway.mu.Unlock()
	if tracked != nil && tracked.Process != nil && isCmdProcessAliveLocked(tracked) {
		wasRunning = true
	}
	if !wasRunning {
		if cfg, cfgErr := h.gatewayStartConfig(); cfgErr == nil {
			pidData := h.sanitizeGatewayPidData(
				ppid.ReadPidFileWithCheck(globalConfigDir()),
				cfg,
			)
			if pidData != nil {
				gateway.mu.Lock()
				if attachErr := attachToGatewayProcessLocked(pidData.PID, cfg); attachErr == nil {
					wasRunning = true
				}
				gateway.mu.Unlock()
			}
		}
	}

	if wasRunning {
		pid, err := stopTrackedGatewayLocked()
		if err != nil && !errors.Is(err, errGatewayNotRunning) {
			return false, err
		}
		_ = pid
	}

	gateway.mu.Lock()
	gateway.shutdown = false
	gateway.crashRestarts = nil
	gateway.mu.Unlock()

	h.closeMaintenanceHandles()
	activeObjectives := pauseObjectiveRuns()
	operationErr := operation()
	reopenErr := h.reopenMaintenanceHandles()
	resumeObjectiveRuns(h, activeObjectives)
	restarted := false
	if wasRunning {
		_, _, restartErr := h.ensureGatewayRunningLocked("starting")
		restarted = restartErr == nil
	}
	gateway.mu.Lock()
	gateway.shutdown = false
	gateway.crashRestarts = nil
	gateway.mu.Unlock()
	if operationErr != nil {
		return restarted, operationErr
	}
	if reopenErr != nil {
		return restarted, reopenErr
	}
	return restarted, nil
}

func (h *Handler) maintenanceDestination(destination string) (string, error) {
	destination = strings.TrimSpace(destination)
	if destination == "" {
		return "", nil
	}
	absolute, err := filepath.Abs(destination)
	if err != nil {
		return "", err
	}
	home, err := filepath.Abs(config.GetHome())
	if err != nil {
		return "", err
	}
	temp, err := filepath.Abs(os.TempDir())
	if err != nil {
		return "", err
	}
	if !pathWithin(home, absolute) && !pathWithin(temp, absolute) {
		return "", &maintenanceDestinationError{path: absolute}
	}
	return absolute, nil
}

func pathWithin(root, target string) bool {
	relative, err := filepath.Rel(root, target)
	return err == nil && relative != ".." && !strings.HasPrefix(relative, ".."+string(filepath.Separator))
}

type maintenanceDestinationError struct {
	path string
}

func (e *maintenanceDestinationError) Error() string {
	return "destination must be inside the Compa home or the system temporary directory: " + e.path
}

func isEmptyJSONBody(err error) bool {
	if err == nil {
		return true
	}
	// decodeJSONBody used here only for optional objects. EOF is handled by
	// callers through this small JSON-protocol check.
	var typeError *json.UnmarshalTypeError
	return err == typeError
}
