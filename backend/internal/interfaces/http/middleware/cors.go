package middleware

import "net/http"

// corsDevOrigin is the Vite dev server origin from quickstart.md §3.
// A production-mode toggle (only enable CORS when ENV != production)
// can be added when an ENV flag is introduced; it is out of scope
// for T018.
const corsDevOrigin = "http://localhost:5173"

// CORS allows the Vite dev origin and exposes the headers the
// frontend's fetch client needs. Preflight (OPTIONS with the
// allowed Origin) is short-circuited with 204; everything else
// passes through with the standard ACAO/ACAM/ACAH/ACEH/ACMA
// headers when the Origin matches.
func CORS(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		if origin == corsDevOrigin {
			h := w.Header()
			h.Set("Access-Control-Allow-Origin", corsDevOrigin)
			h.Set("Vary", "Origin")
			h.Set("Access-Control-Allow-Methods", "GET, POST, DELETE, OPTIONS")
			h.Set("Access-Control-Allow-Headers", "Content-Type, Idempotency-Key, X-Request-ID")
			h.Set("Access-Control-Expose-Headers", "X-Request-ID")
			h.Set("Access-Control-Max-Age", "3600")
		}
		if r.Method == http.MethodOptions && origin == corsDevOrigin {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}
