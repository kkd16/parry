package runtime

import (
	"fmt"

	"github.com/kkd16/parry/internal/policy"
	"github.com/kkd16/parry/internal/store"
	"github.com/kkd16/parry/internal/ui"
)

func recordWithRateLimit(s *store.Store, limit *policy.RateLimit, v Verdict, event store.Event) Verdict {
	count, err := s.RecordEventWithLimit(event, limit.ParseWindow(), limit.Max, string(limit.OnExceed))
	if err != nil {
		ui.Warn(fmt.Sprintf("checking and recording rate limit: %v", err))
		return rateLimitUnavailable()
	}
	if count >= limit.Max {
		return Verdict{
			Action:  string(limit.OnExceed),
			Respond: "deny",
			Message: fmt.Sprintf("Rate limit exceeded: %d/%d in %s", count, limit.Max, limit.Window),
		}
	}
	return v
}

func rateLimitUnavailable() Verdict {
	return Verdict{Action: "block", Respond: "deny", Message: "Parry could not verify the configured rate limit"}
}
