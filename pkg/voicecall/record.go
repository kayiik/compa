package voicecall

import (
	"time"

	"github.com/kayiik/compa/pkg/session/callrecord"
)

func (c *Call) record(sessionID, provider, model string, end Ended) callrecord.Record {
	c.mu.Lock()
	defer c.mu.Unlock()
	record := callrecord.Record{ID: c.ID(), SessionID: sessionID, StartedAt: c.startedAt.UTC(), EndedAt: c.startedAt.Add(time.Duration(end.DurationSeconds * float64(time.Second))).UTC(), DurationSeconds: end.DurationSeconds, UsageSeconds: end.UsageSeconds, Reason: end.Reason, Confirmed: end.Confirmed, Provider: provider, Model: model, Tokens: end.Tokens, TaskIDs: append([]string(nil), c.order...)}
	for _, fragment := range c.transcript.Fragments() {
		record.Captions = append(record.Captions, callrecord.Caption{Speaker: fragment.Speaker, Text: fragment.Text, StartMS: fragment.StartMs, EndMS: fragment.EndMs})
	}
	return record
}
