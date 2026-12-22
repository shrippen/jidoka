package web

import (
	"strings"
	"sync"
	"time"
)

// noticeLife drops a notice nobody fetched, e.g. after a closed tab.
const noticeLife = 5 * time.Minute

// notice is the result of a test message, shown once on the next page.
type notice struct {
	Failed bool
	Reason string
	until  time.Time
}

// notices holds at most one notice per session, in memory only:
//
//	action ─put─► byToken[session] ─take─► next full page
type notices struct {
	mu      sync.Mutex
	byToken map[string]notice
}

func newNotices() *notices {
	return &notices{byToken: map[string]notice{}}
}

// put replaces the session's notice; err nil means sent. Expired notices
// of all sessions go, so the map stays small.
func (n *notices) put(token string, err error, now time.Time) {
	next := notice{until: now.Add(noticeLife)}
	if err != nil {
		// One line per channel; HTML would run them together.
		next.Failed, next.Reason = true, strings.ReplaceAll(err.Error(), "\n", "; ")
	}

	n.mu.Lock()
	defer n.mu.Unlock()

	for k, v := range n.byToken {
		if now.After(v.until) {
			delete(n.byToken, k)
		}
	}
	n.byToken[token] = next
}

// take removes and returns the session's notice; nil without a live one.
func (n *notices) take(token string, now time.Time) *notice {
	n.mu.Lock()
	defer n.mu.Unlock()

	v, ok := n.byToken[token]
	delete(n.byToken, token)
	if !ok || now.After(v.until) {
		return nil
	}
	return &v
}
