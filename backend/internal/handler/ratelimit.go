package handler

import (
	"math"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Limits configures the per-client rate limits. Requests per minute; zero turns a limit off.
type Limits struct {
	// AuthPerMinute covers the two endpoints that call Google (sign-in start and callback).
	AuthPerMinute int
	// APIPerMinute covers every /api/v1 request.
	APIPerMinute int
	// ExportPerMinute covers CSV export, which streams a whole table.
	ExportPerMinute int
	// TrustedProxyHops is how many reverse proxies sit in front of the server (Render and
	// Fly.io: 1). The client address is then taken from X-Forwarded-For, counted from the
	// right, so a header the client made up cannot choose its own address. 0 = no proxy: the
	// TCP peer address is used and the header is ignored.
	TrustedProxyHops int
	// ClientIPHeader names a header that the hosting platform always overwrites with the real
	// client address (Fly.io: Fly-Client-IP). When it holds a valid address it wins over
	// TrustedProxyHops. Only set it where the platform really overwrites it, because a client
	// could otherwise choose its own address.
	ClientIPHeader string
}

const (
	// idleAfter is how long a client must be quiet before its bucket is forgotten (by then it
	// has long since refilled, so forgetting it changes nothing).
	idleAfter   = 10 * time.Minute
	pruneEvery  = time.Minute
	maxTracked  = 50_000 // memory bound: past this, new clients are let through untracked
	minBurst    = 5
	burstDivide = 3
)

type bucket struct {
	tokens float64
	last   time.Time
}

// limiter is a token bucket per client key: it refills perMinute/60 tokens a second up to a
// burst, and every request takes one. In memory only, so each server instance counts separately.
type limiter struct {
	mu        sync.Mutex
	rate      float64 // tokens per second
	burst     float64
	buckets   map[string]*bucket
	lastPrune time.Time
	now       func() time.Time
}

func newLimiter(perMinute int, now func() time.Time) *limiter {
	if now == nil {
		now = time.Now
	}
	burst := perMinute / burstDivide
	if burst < minBurst {
		burst = minBurst
	}
	return &limiter{
		rate:    float64(perMinute) / 60,
		burst:   float64(burst),
		buckets: map[string]*bucket{},
		now:     now,
	}
}

// allow takes a token for key. When there are none it says how long until one is available.
func (l *limiter) allow(key string) (bool, time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	if now.Sub(l.lastPrune) >= pruneEvery {
		for k, b := range l.buckets {
			if now.Sub(b.last) >= idleAfter {
				delete(l.buckets, k)
			}
		}
		l.lastPrune = now
	}
	b, ok := l.buckets[key]
	if !ok {
		if len(l.buckets) >= maxTracked {
			return true, 0 // never let the table grow without bound; refusing everyone would be worse
		}
		b = &bucket{tokens: l.burst, last: now}
		l.buckets[key] = b
	} else {
		b.tokens = math.Min(l.burst, b.tokens+now.Sub(b.last).Seconds()*l.rate)
		b.last = now
	}
	if b.tokens >= 1 {
		b.tokens--
		return true, 0
	}
	wait := time.Duration((1 - b.tokens) / l.rate * float64(time.Second))
	return false, wait
}

// limit is the middleware for one limiter; a nil limiter (limit off) passes everything.
func (h *Handler) limit(l *limiter) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		if l == nil {
			return next
		}
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ok, wait := l.allow(clientKey(r, h.Limits.TrustedProxyHops, h.Limits.ClientIPHeader))
			if !ok {
				secs := int(math.Ceil(wait.Seconds()))
				if secs < 1 {
					secs = 1
				}
				w.Header().Set("Retry-After", strconv.Itoa(secs))
				writeJSON(w, http.StatusTooManyRequests, errorBody{errorDetail{
					Code: "RATE_LIMITED", Message: "too many requests: please wait a moment and try again"}})
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// newLimiterIf returns nil (no limit) for a non-positive rate.
func newLimiterIf(perMinute int) *limiter {
	if perMinute <= 0 {
		return nil
	}
	return newLimiter(perMinute, nil)
}

// clientKey identifies who is calling, for counting. IPv6 addresses are grouped by their /64
// (one customer typically owns a whole /64, so counting single addresses would be free to dodge).
func clientKey(r *http.Request, hops int, header string) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	fromHeader := false
	if header != "" {
		if v := strings.TrimSpace(r.Header.Get(header)); net.ParseIP(v) != nil {
			host, fromHeader = v, true
		}
	}
	if hops > 0 && !fromHeader {
		var parts []string
		for _, v := range r.Header.Values("X-Forwarded-For") {
			for _, p := range strings.Split(v, ",") {
				if p = strings.TrimSpace(p); p != "" {
					parts = append(parts, p)
				}
			}
		}
		// each trusted proxy appends the address it received the request from, so the entry
		// `hops` from the right was written by our own infrastructure. Anything left of it is
		// whatever the client claimed, and is ignored.
		if len(parts) >= hops {
			if net.ParseIP(parts[len(parts)-hops]) != nil {
				host = parts[len(parts)-hops]
			}
		}
	}
	ip := net.ParseIP(host)
	if ip == nil {
		return host
	}
	if v4 := ip.To4(); v4 != nil {
		return v4.String()
	}
	return ip.Mask(net.CIDRMask(64, 128)).String() + "/64"
}
