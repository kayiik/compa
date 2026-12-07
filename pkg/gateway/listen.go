package gateway

import (
	"strconv"

	"github.com/kayiik/compa/pkg/netbind"
)

func openGatewayListeners(host string, port int) (netbind.Plan, netbind.OpenResult, error) {
	plan, err := netbind.BuildPlan(host, netbind.DefaultLoopback)
	if err != nil {
		return netbind.Plan{}, netbind.OpenResult{}, err
	}

	result, err := netbind.OpenPlan(plan, strconv.Itoa(port))
	if err != nil {
		return netbind.Plan{}, netbind.OpenResult{}, err
	}

	return plan, result, nil
}

// gatewayListenerPort uses the bound port while preserving a configured 0 in
// the config/restart signature. A result without listeners is used by service
// fixtures, which keep their explicit configured port.
func gatewayListenerPort(configured int, result netbind.OpenResult) int {
	if port, err := strconv.Atoi(result.Port); err == nil && port > 0 {
		return port
	}
	return configured
}
