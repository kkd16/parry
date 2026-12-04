package runtime

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/kkd16/parry/internal/check"
	"github.com/kkd16/parry/internal/notify"
	"github.com/kkd16/parry/internal/policy"
	"github.com/kkd16/parry/internal/ui"
)

func confirmViaNotify(parent context.Context, p *policy.Policy, tc *check.ToolCall) Verdict {
	prov, ok := notify.GetProvider(p.Notifications.Provider)
	if !ok {
		ui.Warn(fmt.Sprintf("unknown notification provider %q", p.Notifications.Provider))
		return resolveVerdict(p, p.CheckModeConfirm)
	}

	confirmer, err := prov.NewConfirmer(p.Notifications.ProviderConfig())
	if err != nil {
		ui.Warn(fmt.Sprintf("setting up confirmation: %v", err))
		return resolveVerdict(p, p.CheckModeConfirm)
	}

	timeout := p.Notifications.ParseTimeout()
	if deadline, ok := parent.Deadline(); ok {
		timeout = min(timeout, max(0, time.Until(deadline)))
	}
	ctx, cancel := context.WithTimeout(parent, timeout)
	defer cancel()

	ui.Progress(fmt.Sprintf("waiting for confirmation (%s timeout)...", timeout))

	approved, err := confirmer.Confirm(ctx, notify.ConfirmRequest{
		Tool:    string(tc.Tool),
		RawName: tc.RawName,
		Command: tc.Summary(),
	})
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			ui.Warn(fmt.Sprintf("confirmation timed out after %s", timeout))
		} else {
			ui.Warn(fmt.Sprintf("requesting confirmation: %v", err))
		}
		return resolveVerdict(p, p.CheckModeConfirm)
	}
	if approved {
		return Verdict{"allow", "allow", ""}
	}
	return Verdict{"block", "deny", "Denied via notification"}
}
