package runtime

import (
	"fmt"
	"testing"
	"time"

	"github.com/kkd16/parry/internal/policy"
	"github.com/kkd16/parry/internal/store"
	"github.com/stretchr/testify/require"
)

func seedRateLimitEvents(tb testing.TB, s *store.Store, n int, session string) {
	tb.Helper()
	for range n {
		require.NoError(tb, s.RecordEvent(store.Event{
			ToolName:  "shell",
			Action:    "allow",
			Mode:      "enforce",
			Session:   session,
			ToolInput: map[string]any{},
		}))
	}
}

func TestRecordWithRateLimit(t *testing.T) {
	pinCwd(t)
	session := store.Session()
	allow := Verdict{Action: "allow", Respond: "allow"}
	for _, example := range []struct {
		name       string
		session    string
		count      int
		window     string
		onExceed   policy.Action
		wantDenied bool
	}{
		{"below limit", session, 2, "1m", policy.Block, false},
		{"at limit", session, 5, "1m", policy.Block, true},
		{"over limit", session, 7, "1m", policy.Block, true},
		{"confirmation verdict", session, 5, "1m", policy.Confirm, true},
		{"different session", "other-session", 10, "1m", policy.Block, false},
		{"outside window", session, 5, "1s", policy.Block, false},
	} {
		t.Run(example.name, func(t *testing.T) {
			s := openStoreAt(t, tempDB(t))
			seedRateLimitEvents(t, s, example.count, example.session)
			if example.window == "1s" {
				time.Sleep(2500 * time.Millisecond)
			}
			event := store.NewEvent(shellToolCall("ls"), allow.Action, "enforce")
			limit := &policy.RateLimit{Window: example.window, Max: 5, OnExceed: example.onExceed}
			got := recordWithRateLimit(s, limit, allow, event)
			if example.wantDenied {
				require.Equal(t, string(example.onExceed), got.Action)
				require.Equal(t, "deny", got.Respond)
				require.Contains(t, got.Message, fmt.Sprintf("%d/5", example.count))
			} else {
				require.Equal(t, allow, got)
			}
		})
	}
}
