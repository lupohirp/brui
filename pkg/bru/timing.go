package bru

import (
	"crypto/tls"
	"net/http/httptrace"
	"sync"
	"time"
)

// RequestTiming breaks a request down into its phases, measured on the last
// hop when there were redirects. Phases that did not happen (a reused
// connection skips DNS, connect and TLS) are zero.
type RequestTiming struct {
	DNSMs      float64 `json:"dnsMs"`
	ConnectMs  float64 `json:"connectMs"`
	TLSMs      float64 `json:"tlsMs"`
	WaitMs     float64 `json:"waitMs"` // request written -> first response byte
	DownloadMs float64 `json:"downloadMs"`
	TotalMs    float64 `json:"totalMs"` // whole exchange, redirects included
	Reused     bool    `json:"reused"`
	RemoteAddr string  `json:"remoteAddr,omitempty"`
	Protocol   string  `json:"protocol,omitempty"`
	TLSVersion string  `json:"tlsVersion,omitempty"`
	Redirects  int     `json:"redirects,omitempty"`
}

type timingTrace struct {
	mu                         sync.Mutex
	dnsStart, connStart        time.Time
	tlsStart, wrote, firstByte time.Time
	t                          RequestTiming
	hops                       int
}

func ms(d time.Duration) float64 { return float64(d.Microseconds()) / 1000 }

func (tt *timingTrace) clientTrace() *httptrace.ClientTrace {
	lock := func(f func()) { tt.mu.Lock(); f(); tt.mu.Unlock() }
	return &httptrace.ClientTrace{
		GetConn: func(string) {
			lock(func() {
				// a new hop: forget the previous one's phases
				tt.hops++
				total := tt.t.TotalMs
				tt.t = RequestTiming{TotalMs: total}
				tt.wrote, tt.firstByte = time.Time{}, time.Time{}
			})
		},
		DNSStart: func(httptrace.DNSStartInfo) { lock(func() { tt.dnsStart = time.Now() }) },
		DNSDone: func(httptrace.DNSDoneInfo) {
			lock(func() {
				if !tt.dnsStart.IsZero() {
					tt.t.DNSMs = ms(time.Since(tt.dnsStart))
				}
			})
		},
		ConnectStart: func(string, string) { lock(func() { tt.connStart = time.Now() }) },
		ConnectDone: func(string, string, error) {
			lock(func() {
				if !tt.connStart.IsZero() {
					tt.t.ConnectMs = ms(time.Since(tt.connStart))
				}
			})
		},
		TLSHandshakeStart: func() { lock(func() { tt.tlsStart = time.Now() }) },
		TLSHandshakeDone: func(cs tls.ConnectionState, _ error) {
			lock(func() {
				if !tt.tlsStart.IsZero() {
					tt.t.TLSMs = ms(time.Since(tt.tlsStart))
				}
				tt.t.TLSVersion = tls.VersionName(cs.Version)
			})
		},
		GotConn: func(info httptrace.GotConnInfo) {
			lock(func() {
				tt.t.Reused = info.Reused
				if info.Conn != nil {
					tt.t.RemoteAddr = info.Conn.RemoteAddr().String()
				}
			})
		},
		WroteRequest:         func(httptrace.WroteRequestInfo) { lock(func() { tt.wrote = time.Now() }) },
		GotFirstResponseByte: func() { lock(func() { tt.firstByte = time.Now() }) },
	}
}

// finish completes the timing once the body has been read.
func (tt *timingTrace) finish(start, end time.Time, proto string) *RequestTiming {
	tt.mu.Lock()
	defer tt.mu.Unlock()
	t := tt.t
	if !tt.wrote.IsZero() && !tt.firstByte.IsZero() {
		t.WaitMs = ms(tt.firstByte.Sub(tt.wrote))
	}
	if !tt.firstByte.IsZero() {
		t.DownloadMs = ms(end.Sub(tt.firstByte))
	}
	t.TotalMs = ms(end.Sub(start))
	t.Protocol = proto
	t.Redirects = max(tt.hops-1, 0)
	return &t
}
