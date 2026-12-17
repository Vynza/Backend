package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestAuthLimit(t *testing.T) {
	h := AuthLimit(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) }))
	for i := 0; i <= 21; i++ {
		r := httptest.NewRequest("POST", "/", nil)
		if i == 21 {
			r.RemoteAddr = "127.0.0.2:80"
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if (w.Code == 429) != (i == 20) {
			t.Fatal(i, w.Code)
		}
	}
}
