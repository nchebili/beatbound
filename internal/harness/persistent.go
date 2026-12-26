package harness

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/gofrs/flock"
	"github.com/nchebili/beatbound/internal/radar"
	"github.com/stacklok/mecatl/adapters/jsonlstore"
	"github.com/stacklok/mecatl/engine/port"
	"github.com/stacklok/mecatl/engine/session"
)

// Persistent opens one local planning session per directory. Only a completed
// turn is eligible for re-opening; interrupted operations are never replayed.
func Persistent(ctx context.Context, input radar.Input, dir string) (Report, error) {
	return PersistentWithExport(ctx, input, dir, nil)
}

func PersistentWithExport(ctx context.Context, input radar.Input, dir string, export *ExportOptions) (Report, error) {
	var report Report
	if err := input.Validate(); err != nil {
		return report, err
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return report, err
	}
	info, err := os.Lstat(dir)
	if err != nil {
		return report, err
	}
	if !info.IsDir() || info.Mode().Perm()&0077 != 0 {
		return report, fmt.Errorf("session directory must be private (0700)")
	}
	lock := flock.New(filepath.Join(dir, "beatbound.lock"))
	acquired, err := lock.TryLock()
	if err != nil {
		return report, err
	}
	if !acquired {
		return report, fmt.Errorf("another Beatbound process is using this session directory")
	}
	defer lock.Close()
	store, err := jsonlstore.New(dir)
	if err != nil {
		return report, err
	}
	const id session.SessionID = "beatbound"
	ref := session.EnvironmentRef{Kind: session.EnvKindMem, ID: "/beatbound", Revision: "v1"}
	sess, err := store.Load(ctx, id)
	switch {
	case errors.Is(err, port.ErrSessionNotFound):
		sess = session.New(id, session.ModeDefault, ref, session.Limits{}, time.Now())
	case err != nil:
		return report, fmt.Errorf("load session: %w", err)
	default:
		if sess.EnvironmentRef != ref {
			return report, fmt.Errorf("saved environment does not match Beatbound")
		}
		if err := sess.Reopen(); err != nil {
			return report, fmt.Errorf("session did not finish cleanly; preserve the log and use a new directory: %w", err)
		}
	}
	return offline(ctx, input, store, store, sess, export)
}

func lastPlan(sess *session.Session) *radar.Plan {
	if sess.Conversation == nil {
		return nil
	}
	msgs := sess.Conversation.Messages
	for i := len(msgs) - 1; i >= 0; i-- {
		r := msgs[i].ToolResult
		if r == nil || r.IsError || !strings.HasPrefix(string(r.CallID), "plan-") {
			continue
		}
		var plan radar.Plan
		if json.Unmarshal([]byte(r.Content), &plan) == nil {
			return &plan
		}
	}
	return nil
}
