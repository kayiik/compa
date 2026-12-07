package api

import (
	"strings"
	"testing"
)

// Tools run as the user's account and the workspace limit is a guard, so no
// tool description may promise a sandbox.
func TestToolCatalogDescriptionsDoNotClaimASandbox(t *testing.T) {
	for _, entry := range toolCatalog {
		if strings.Contains(strings.ToLower(entry.Description), "sandbox") {
			t.Errorf("tool %q claims a sandbox: %q", entry.Name, entry.Description)
		}
	}
}
