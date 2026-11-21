package main

import (
	"path/filepath"
	"testing"

	"github.com/kayiik/compa/pkg/config"
	"github.com/kayiik/compa/pkg/pairing"
)

func TestFakeSenderUsesRealPairingAndOwnerAdmission(t *testing.T) {
	home := t.TempDir()
	t.Setenv("COMPA_HOME", home)
	cfg := config.DefaultConfig()
	cfg.Channels["slack"] = &config.Channel{Type: config.ChannelSlack, Enabled: false}
	file := filepath.Join(home, "config.json")
	if err := config.SaveConfig(file, cfg); err != nil {
		t.Fatal(err)
	}
	before, err := deliver(home, "UAT_OWNER")
	if err != nil || before.Admitted || !before.Pending {
		t.Fatalf("unpaired = %+v, %v", before, err)
	}
	cfg.Channels["slack"].AllowFrom = config.FlexibleStringSlice{"slack:UAT_OWNER"}
	if err := config.SaveConfig(file, cfg); err != nil {
		t.Fatal(err)
	}
	if err := pairing.RemoveChannel(home, "slack"); err != nil {
		t.Fatal(err)
	}
	after, err := deliver(home, "UAT_OWNER")
	if err != nil || !after.Admitted || !after.Owner || after.Pending {
		t.Fatalf("owner = %+v, %v", after, err)
	}
	stranger, err := deliver(home, "UAT_STRANGER")
	if err != nil || stranger.Admitted || stranger.Pending {
		t.Fatalf("stranger = %+v, %v", stranger, err)
	}
}
