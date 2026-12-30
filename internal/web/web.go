// Package web serves the view on this computer only.
package web

// @relation(R-SAFE-1, scope=file)

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"os/exec"
	"runtime"
	"time"

	"github.com/otherland223/chopper/internal/session"
	"github.com/otherland223/chopper/internal/topics"
)

//go:embed static
var static embed.FS

type server struct {
	root, token, host string
}

// Serve runs until ctx ends.
func Serve(ctx context.Context, root string, port int, open bool) error {
	l, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		return err
	}
	b := make([]byte, 16)
	rand.Read(b)
	s := &server{root: root, token: hex.EncodeToString(b), host: l.Addr().String()}
	url := "http://" + s.host + "/#" + s.token
	fmt.Println("Chopper is open at", url)
	fmt.Println("Stop it with Ctrl+C.")
	if open {
		openBrowser(url)
	}
	h := &http.Server{Handler: s.handler(), ReadHeaderTimeout: 10 * time.Second}
	go func() {
		<-ctx.Done()
		h.Close()
	}()
	if err := h.Serve(l); err != http.ErrServerClosed {
		return err
	}
	return nil
}

func openBrowser(url string) {
	name, args := "xdg-open", []string{url}
	switch runtime.GOOS {
	case "darwin":
		name = "open"
	case "windows":
		name, args = "rundll32", []string{"url.dll,FileProtocolHandler", url}
	}
	cmd := exec.Command(name, args...)
	if cmd.Start() == nil {
		go cmd.Wait()
	}
}

func (s *server) handler() http.Handler {
	files, _ := fs.Sub(static, "static")
	mux := http.NewServeMux()
	mux.Handle("GET /", http.FileServerFS(files))
	mux.HandleFunc("GET /api/sessions", s.api(func(r *http.Request) (any, error) { return session.List(s.root) }))
	mux.HandleFunc("GET /api/sessions/{id}", s.api(func(r *http.Request) (any, error) {
		x, err := s.load(r)
		if err != nil {
			return nil, err
		}
		x.Clip()
		return x, nil
	}))
	mux.HandleFunc("GET /api/sessions/{id}/find", s.api(func(r *http.Request) (any, error) {
		x, err := s.load(r)
		if err != nil {
			return nil, err
		}
		return x.Find(r.URL.Query().Get("text")), nil
	}))
	mux.HandleFunc("GET /api/sessions/{id}/strip", s.api(func(r *http.Request) (any, error) {
		x, err := s.load(r)
		if err != nil {
			return nil, err
		}
		for i := range x.Turns {
			x.Turns[i].Parts = nil
		}
		return x.Turns, nil
	}))
	mux.HandleFunc("POST /api/sessions/{id}/topics", s.api(func(r *http.Request) (any, error) {
		x, err := s.load(r)
		if err != nil {
			return nil, err
		}
		return topics.Group(r.Context(), x)
	}))
	mux.HandleFunc("POST /api/sessions/{id}/cut", s.api(func(r *http.Request) (any, error) {
		x, err := s.load(r)
		if err != nil {
			return nil, err
		}
		var c struct {
			session.Cut
			Keys map[int]string `json:"keys"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(nil, r.Body, 1<<20)).Decode(&c); err != nil {
			return nil, err
		}
		// In a running session, /rewind and a compaction give the numbers to other turns.
		for _, n := range append(append([]int{}, c.Turns...), c.Outputs...) {
			if n < 0 || n >= len(x.Turns) || c.Keys[n] == "" || x.Turns[n].Key != c.Keys[n] {
				return nil, fmt.Errorf("the session has changed since it was opened, open it again")
			}
		}
		res, err := x.Write(c.Cut)
		if err != nil {
			return nil, err
		}
		return map[string]any{"id": res.ID, "title": res.Title, "removed": res.Removed, "thinking": res.Thinking, "warning": res.Warning, "command": res.Command()}, nil
	}))
	return s.guard(mux)
}

func (s *server) load(r *http.Request) (*session.Session, error) {
	e, err := session.Find(s.root, r.PathValue("id"))
	if err != nil {
		return nil, err
	}
	x, err := session.Load(e.Path)
	if err == nil && x.Title == "" {
		x.Title = e.Title
	}
	return x, err
}

// guard refuses requests that a foreign page could send to this port.
func (s *server) guard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != s.host {
			http.Error(w, "wrong host", http.StatusForbidden)
			return
		}
		w.Header().Set("Content-Security-Policy", "default-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'none'")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Cache-Control", "no-store")
		next.ServeHTTP(w, r)
	})
}

func (s *server) api(f func(*http.Request) (any, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if subtle.ConstantTimeCompare([]byte(r.Header.Get("X-Chopper-Token")), []byte(s.token)) != 1 {
			http.Error(w, `{"error":"open the address that chopper printed"}`, http.StatusUnauthorized)
			return
		}
		v, err := f(r)
		w.Header().Set("Content-Type", "application/json")
		if err != nil {
			w.WriteHeader(http.StatusUnprocessableEntity)
			v = map[string]string{"error": err.Error()}
		}
		json.NewEncoder(w).Encode(v)
	}
}
