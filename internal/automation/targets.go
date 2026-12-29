package automation

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
)

var errInventory = errors.New("cannot verify the requested inventory hosts. Refresh the inventory and select the hosts again")

func resolveTargets(names []string, inventory []Known, groups map[string]bool) ([]Known, error) {
	byName := map[string]Known{}
	for _, h := range inventory {
		if _, dup := byName[h.Name]; dup {
			return nil, errInventory
		}
		byName[h.Name] = h
	}
	var out []Known
	for _, name := range names {
		h, ok := byName[name]
		if !ok || groups[name] {
			return nil, fmt.Errorf("%q is missing or also names a group: %w", name, errInventory)
		}
		out = append(out, h)
	}
	return out, nil
}

// ansible-playbook --list-hosts lists each play separately. Reject partial,
// unreadable or expanded selections before invoking a playbook for real.
func verifyHostList(data []byte, names []string) error {
	wanted := map[string]bool{}
	for _, n := range names {
		wanted[n] = true
	}
	seen := map[string]bool{}
	left := 0
	for line := range strings.Lines(string(data)) {
		line = strings.TrimSpace(line)
		if left > 0 {
			if !wanted[line] {
				return fmt.Errorf("unexpected playbook target %q: %w", line, errInventory)
			}
			seen[line] = true
			left--
		} else if strings.HasPrefix(line, "hosts (") {
			s, ok := strings.CutSuffix(strings.TrimPrefix(line, "hosts ("), "):")
			n, err := strconv.Atoi(s)
			if !ok || err != nil || n < 0 || n > len(wanted) {
				return errInventory
			}
			left = n
		}
	}
	if left != 0 || len(seen) != len(wanted) {
		return errInventory
	}
	return nil
}

// Cancel on a separate, bounded context even when the caller has gone
// away. An accepted request is only an acknowledgement, not a final state.
func (a *AWX) cancelJob(parent context.Context, resource, id string) Result {
	ctx, stop := context.WithTimeout(context.WithoutCancel(parent), 8*time.Second)
	defer stop()
	prefix := "Job " + id
	if err := a.do(ctx, http.MethodPost, resource+"cancel/", nil, map[string]any{}, nil); err != nil {
		return Result{"failed", fmt.Sprintf("%s cancellation failed. It may still be running. Check the controller immediately. %v", prefix, err)}
	}
	for attempt := 0; attempt < 5; attempt++ {
		var job struct{ Status string }
		if err := a.do(ctx, http.MethodGet, resource, nil, nil, &job); err != nil {
			break
		}
		switch job.Status {
		case "canceled", "cancelled":
			return Result{"stopped", prefix + " cancellation confirmed by the controller. Changes may already have occurred."}
		case "failed", "successful", "error":
			return Result{"failed", prefix + " ended with status " + job.Status + " before cancellation was confirmed. Review the job output."}
		}
		if attempt < 4 {
			select {
			case <-ctx.Done():
			case <-time.After(min(a.every, 500*time.Millisecond)):
			}
		}
		if ctx.Err() != nil {
			break
		}
	}
	return Result{"failed", prefix + " cancellation requested but unconfirmed. It may still be running. Check the controller immediately."}
}
