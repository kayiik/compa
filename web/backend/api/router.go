package api

import (
	"context"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"

	"golang.org/x/time/rate"

	"github.com/kayiik/compa/pkg/modelservice"
	"github.com/kayiik/compa/web/backend/launcherconfig"
)

// Handler serves HTTP API requests.
type Handler struct {
	configPath                      string
	gatewayRestartAfterModuleChange func() (int, error)
	maintenanceClose                func()
	maintenanceReopen               func() error
	maintenancePasswordStore        PasswordStore
	maintenanceSetupToken           string
	serverPort                      int
	serverPublic                    bool
	serverPublicExplicit            bool
	serverHostInput                 string
	serverHostExplicit              bool
	serverCIDRs                     []string
	serverAllowLocalhostBypass      bool
	serverTrustedProxyCIDRs         []string
	debug                           bool
	providerCredentialResolver      func(string) (string, error)
	providerCatalogHTTPClient       *http.Client
	providerCatalogSync             func(context.Context, ProviderCatalogSyncInput) ([]CatalogModel, error)
	providerAnonymousVerify         modelservice.AnonymousVerifyFunc
	// modelResolver checks model selections against the config and the
	// saved catalogs.
	modelResolver *modelservice.Resolver
	// Serializes model-related config writes. Other config endpoints still
	// coordinate their own load-modify-save cycles.
	configMu sync.Mutex
	// whatsappLink is the WhatsApp page's QR linking.
	whatsappLink whatsappLinkState
	// liveApplies tracks the background applies of saved changes that
	// ApplyLiveChanges and a pairing approval schedule, so tests can wait
	// for them.
	liveApplies sync.WaitGroup
	// pendingLiveApplies counts the saves and applies whose live changes
	// may not have reached the running gateway yet; while it is not zero,
	// the gateway status leaves the live parts of the config out.
	pendingLiveApplies atomic.Int32
	// automationLimiters is keyed by immutable trigger-token ID, not display
	// name, so renaming a token can never reset its request budget.
	automationMu       sync.Mutex
	automationLimiters map[string]*rate.Limiter
	extensionFlowsState
}

// NewHandler creates an instance of the API handler.
func NewHandler(configPath string) *Handler {
	h := &Handler{
		configPath:                 configPath,
		serverPort:                 launcherconfig.DefaultPort,
		serverAllowLocalhostBypass: launcherconfig.Default().AllowLocalhostBypass,
		extensionFlowsState:        extensionFlowsState{extensionFlows: make(map[string]*extensionFlow)},
		automationLimiters:         make(map[string]*rate.Limiter),
	}
	h.providerCredentialResolver = modelservice.ResolveCredentialReference
	h.providerCatalogHTTPClient = http.DefaultClient
	h.providerCatalogSync = h.syncProviderCatalog
	h.modelResolver = modelservice.NewResolver()
	return h
}

// SetGatewayRestartAfterModuleChange connects module lifecycle mutations to
// the running gateway. Modules are discovered when the gateway starts, so
// installing, removing or changing enabled state must refresh it.
func (h *Handler) SetGatewayRestartAfterModuleChange(restart func() (int, error)) {
	h.gatewayRestartAfterModuleChange = restart
}

func (h *Handler) restartGatewayAfterModuleChange() error {
	if h.gatewayRestartAfterModuleChange == nil {
		return nil
	}
	_, err := h.gatewayRestartAfterModuleChange()
	return err
}

// RestartGatewayForModuleChange refreshes the gateway only while it is active.
// Module state is still persisted when the gateway is stopped: the next start
// will discover it, and a stopped gateway must not be started as a side effect
// of a module mutation.
func (h *Handler) RestartGatewayForModuleChange() (int, error) {
	if !gatewayRestartsOnConfigChange(h.gatewayStatusData()) {
		return 0, nil
	}
	return h.RestartGateway()
}

// SetServerOptions stores current backend listen options for fallback behavior.
func (h *Handler) SetServerOptions(port int, public bool, publicExplicit bool, allowedCIDRs []string) {
	h.serverPort = port
	h.serverPublic = public
	h.serverPublicExplicit = publicExplicit
	h.serverHostInput = ""
	h.serverHostExplicit = false
	h.serverCIDRs = append([]string(nil), allowedCIDRs...)
}

func (h *Handler) SetServerAccessOptions(allowLocalhostBypass bool, trustedProxyCIDRs []string) {
	h.serverAllowLocalhostBypass = allowLocalhostBypass
	h.serverTrustedProxyCIDRs = append([]string(nil), trustedProxyCIDRs...)
}

// SetServerBindHost stores the launcher's effective bind host.
// When explicit is true, hostInput is the normalized -host / COMPA_LAUNCHER_HOST value.
func (h *Handler) SetServerBindHost(hostInput string, explicit bool) {
	h.serverHostInput = strings.TrimSpace(hostInput)
	if !explicit {
		h.serverHostInput = ""
	}
	h.serverHostExplicit = explicit
}

func (h *Handler) SetDebug(debug bool) {
	h.debug = debug
}

// SetMaintenanceClose installs a callback that releases launcher-owned handles
// before the Compa home is restored or deleted.
func (h *Handler) SetMaintenanceClose(closeStore func()) {
	h.maintenanceClose = closeStore
}

// SetMaintenanceReopen installs a callback that restores password-store, log
// and panic-log handles after maintenance changes the Compa home.
func (h *Handler) SetMaintenanceReopen(reopen func() error) {
	h.maintenanceReopen = reopen
}

func (h *Handler) SetMaintenancePasswordStore(store PasswordStore) {
	h.maintenancePasswordStore = store
}

func (h *Handler) SetMaintenanceSetupToken(token string) {
	h.maintenanceSetupToken = token
}

// RegisterRoutes binds all API endpoint handlers to the ServeMux.
func (h *Handler) RegisterRoutes(mux *http.ServeMux) {
	// Config CRUD
	h.registerConfigRoutes(mux)

	// Web chat channel (WebSocket and media proxy)
	h.registerWebChatRoutes(mux)

	// Gateway process lifecycle
	h.registerGatewayRoutes(mux)

	// Compitas: computes, enrollment and peer agents
	h.registerComputeRoutes(mux)

	// Session history
	h.registerSessionRoutes(mux)

	// Stored provider API keys
	h.registerCredentialRoutes(mux)

	// Provider instances, their catalogs, model routes and the default model
	h.registerProviderInstanceRoutes(mux)
	h.registerDefaultModelRoutes(mux)
	h.registerExtensionRoutes(mux)

	// Voice conversation routes (Cascade STT/TTS & Live mode)
	h.registerVoiceRoutes(mux)

	// Channel catalog (for frontend navigation/config pages)
	h.registerChannelRoutes(mux)

	// Skills and tools support/actions
	h.registerSkillRoutes(mux)
	h.registerToolRoutes(mux)

	// Main-agent automation trigger tokens and machine turn endpoint.
	h.registerAutomationRoutes(mux)

	// OS startup / launch-at-login
	h.registerStartupRoutes(mux)

	// Launcher service parameters (port/public)
	h.registerLauncherConfigRoutes(mux)

	// Self-update endpoint (requires dashboard auth)
	h.registerUpdateRoutes(mux)

	// Desktop maintenance and native shell surfaces
	h.registerMaintenanceRoutes(mux)

	// Detached module lifecycle: install, remove, inspect, invoke
	h.registerModuleRoutes(mux)

	// Runtime build/version metadata
	h.registerVersionRoutes(mux)

	// WhatsApp QR linking
	h.registerWhatsAppRoutes(mux)
}

// Shutdown gracefully shuts down the handler, stopping the gateway if it was started by this handler.
func (h *Handler) Shutdown() {
	stopObjectiveRuns()
	h.StopGateway()
}
