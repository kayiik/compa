// fake-channel drives the real shared admission path without a chat transport.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/kayiik/compa/pkg/bus"
	"github.com/kayiik/compa/pkg/channels"
	"github.com/kayiik/compa/pkg/config"
	"github.com/kayiik/compa/pkg/logger"
	"github.com/kayiik/compa/pkg/pairing"
)

type receipt struct {
	Admitted bool `json:"admitted"`
	Owner    bool `json:"owner"`
	Pending  bool `json:"pending"`
}

func deliver(home, senderID string) (receipt, error) {
	var result receipt
	cfg, err := config.LoadConfig(filepath.Join(home, "config.json"))
	if err != nil {
		return result, err
	}
	slot := cfg.Channels.Get("slack")
	if slot == nil || slot.Enabled {
		return result, errors.New("fixture requires a disabled channel slot")
	}
	messageBus := bus.NewMessageBus()
	defer messageBus.Close()
	channel := channels.NewBaseChannel("slack", nil, messageBus, []string(slot.AllowFrom))
	channel.RequireOwner()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	sender := bus.SenderInfo{Platform: "slack", PlatformID: senderID, CanonicalID: "slack:" + senderID, DisplayName: "UAT Owner"}
	err = channel.HandleMessageWithContext(ctx, "uat-chat", "UAT_PAIRING_INPUT", nil,
		bus.InboundContext{Channel: "slack", ChatID: "uat-chat", ChatType: "direct", SenderID: sender.CanonicalID}, sender)
	if err != nil {
		return result, err
	}
	select {
	case message := <-messageBus.InboundChan():
		result.Admitted, result.Owner = true, message.Context.SenderIsOwner
	default:
	}
	requests, err := pairing.List(home, "slack")
	if err != nil {
		return result, err
	}
	for _, request := range requests {
		if request.SenderID == sender.CanonicalID {
			result.Pending = true
		}
	}
	return result, nil
}

func main() {
	home := flag.String("home", "", "Isolated UAT home (required)")
	sender := flag.String("sender", "UAT_OWNER", "Fake sender identifier")
	flag.Parse()
	logger.SetLevel(logger.ERROR)
	if !filepath.IsAbs(*home) {
		fmt.Fprintln(os.Stderr, "an absolute isolated home is required")
		os.Exit(1)
	}
	if err := os.Setenv("COMPA_HOME", *home); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	result, err := deliver(*home, *sender)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	_ = json.NewEncoder(os.Stdout).Encode(result)
}
