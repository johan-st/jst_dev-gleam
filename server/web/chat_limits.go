package web

import (
	"net"
	"net/http"
	"net/netip"
	"os"
	"sync"
	"time"
)

// Share burst budgets across sockets. Each preview/app process bounds its
// own memory, including when a guest rotates their cookie.
type chatLimits struct {
	mu      sync.Mutex
	entries map[string]chatBudget
	sweep   time.Time
}
type chatBudget struct {
	tokens float64
	at     time.Time
}

func (l *chatLimits) allow(key string, burst int, interval time.Duration, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.entries == nil {
		l.entries = make(map[string]chatBudget)
	}
	if now.After(l.sweep) {
		for k, b := range l.entries {
			if now.Sub(b.at) > 10*time.Minute {
				delete(l.entries, k)
			}
		}
		l.sweep = now.Add(time.Minute)
	}
	b, ok := l.entries[key]
	if !ok {
		if len(l.entries) >= 32768 {
			return false
		}
		b = chatBudget{float64(burst), now}
	}
	b.tokens = min(float64(burst), b.tokens+now.Sub(b.at).Seconds()/interval.Seconds())
	b.at = now
	accepted := b.tokens >= 1
	if accepted {
		b.tokens--
	}
	l.entries[key] = b
	return accepted
}

// Only trust Fly's client header on Fly. Chat and diagnostics use this
// address in memory only. Short URL redirects also log it after the 302.
func clientHost(r *http.Request) string {
	if os.Getenv("FLY_APP_NAME") != "" && os.Getenv("FLY_REGION") != "local" {
		if addr, err := netip.ParseAddr(r.Header.Get("Fly-Client-IP")); err == nil && addr.Zone() == "" {
			return addr.String()
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	addr, err := netip.ParseAddr(host)
	if err != nil {
		return ""
	}
	return addr.WithZone("").String()
}

func (b chatBoundary) allowed(r *http.Request, kind string) bool {
	burst, interval := 12, 500*time.Millisecond
	switch kind {
	case "file":
		burst, interval = 3, 30*time.Second
	case "request":
		burst, interval = 4, time.Minute
	case "typing":
		burst, interval = 3, time.Second
	case "read":
		burst, interval = 20, 200*time.Millisecond
	}
	user := chatIdentity(r)
	now := time.Now()
	if user == "" {
		return false
	}
	if userIDFromRequest(r) == "" {
		host := clientHost(r)
		if !b.limits.allow(kind+"/ip/"+host, 4*burst, interval/4, now) {
			return false
		}
	}
	return b.limits.allow(kind+"/user/"+user, burst, interval, now)
}
