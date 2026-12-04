package runtime

import (
	"context"
	"fmt"

	"github.com/kkd16/parry/internal/check"
	"github.com/kkd16/parry/internal/policy"
	"github.com/kkd16/parry/internal/store"
	"github.com/kkd16/parry/internal/ui"
)

type Engine struct {
	policy *policy.Engine
	dbPath string
}

func New(pol *policy.Engine, dbPath string) *Engine {
	return &Engine{policy: pol, dbPath: dbPath}
}

func (e *Engine) Decide(ctx context.Context, tc *check.ToolCall) Verdict {
	action, err := e.policy.Evaluate(tc.Tool, tc.ToolInput)
	if err != nil {
		return Verdict{Action: "block", Respond: "deny", Message: err.Error()}
	}
	p := e.policy.Policy()

	var v Verdict
	if action == policy.Confirm && p.NotificationsEnabled() && p.Mode == "enforce" {
		v = confirmViaNotify(ctx, p, tc)
	} else {
		v = resolveVerdict(p, action)
	}

	limit := p.RateLimit
	enforceRateLimit := v.Respond != "deny" && p.Mode == "enforce" && limit != nil && limit.OnExceed != policy.Allow
	s, err := store.Open(e.dbPath)
	if err != nil {
		ui.Warn(fmt.Sprintf("opening event log: %v", err))
		if enforceRateLimit {
			return rateLimitUnavailable()
		}
		return v
	}
	defer func() { _ = s.Close() }()

	ev := store.NewEvent(tc, v.Action, p.Mode)
	if enforceRateLimit {
		return recordWithRateLimit(s, limit, v, ev)
	}
	if p.Mode == "observe" {
		ev.WouldAction = string(action)
	}
	if err := s.RecordEvent(ev); err != nil {
		ui.Warn(fmt.Sprintf("recording event: %v", err))
	}
	return v
}
