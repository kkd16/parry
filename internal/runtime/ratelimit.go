package runtime

import (
	"fmt"
	"time"

	"github.com/kkd16/parry/internal/policy"
	"github.com/kkd16/parry/internal/store"
	"github.com/kkd16/parry/internal/ui"
)

func applyRateLimit(s *store.Store, p *policy.Policy, v Verdict) Verdict {
	window := p.RateLimit.ParseWindow()
	count, err := s.CountSince(store.Session(), time.Now().UTC().Add(-window))
	if err != nil {
		ui.Warn(fmt.Sprintf("checking rate limit: %v", err))
		return v
	}
	if count >= p.RateLimit.Max {
		return Verdict{
			Action:  string(p.RateLimit.OnExceed),
			Respond: "deny",
			Message: fmt.Sprintf("Rate limit exceeded: %d/%d in %s", count, p.RateLimit.Max, p.RateLimit.Window),
		}
	}
	return v
}
