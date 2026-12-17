package middleware

import (
	"net"
	"net/http"
	"sync"
	"time"
)

func AuthLimit(next http.Handler) http.Handler {
	var mu sync.Mutex
	window := time.Now()
	counts := map[string]int{}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ip, _, _ := net.SplitHostPort(r.RemoteAddr)
		mu.Lock()
		if time.Since(window) >= time.Minute {
			counts = map[string]int{}
			window = time.Now()
		}
		counts[ip]++
		limited := counts[ip] > 20
		mu.Unlock()
		if limited {
			w.Header().Set("Retry-After", "60")
			http.Error(w, `{"error":"Too many attempts"}`, 429)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 8192)
		next.ServeHTTP(w, r)
	})
}
