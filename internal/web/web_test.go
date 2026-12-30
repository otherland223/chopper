package web

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// @relation(R-SAFE-1, scope=line)
func TestForeignRequestsAreRefused(t *testing.T) {
	h := (&server{root: t.TempDir(), token: "secret", host: "127.0.0.1:1"}).handler()
	for _, c := range []struct {
		host, token string
		want        int
	}{{"127.0.0.1:1", "secret", 200}, {"127.0.0.1:1", "", 401}, {"127.0.0.1:1", "wrong", 401}, {"evil.example:1", "secret", 403}} {
		r := httptest.NewRequest("GET", "/api/sessions", nil)
		r.Host = c.host
		r.Header.Set("X-Chopper-Token", c.token)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != c.want {
			t.Errorf("host %q, token %q: %d, want %d", c.host, c.token, w.Code, c.want)
		}
	}
}

// @relation(R-CUT-10, scope=line)
func TestCutOfAnotherTurnIsRefused(t *testing.T) {
	root, id := t.TempDir(), "11111111-1111-4111-8111-111111111111"
	os.Mkdir(filepath.Join(root, "p"), 0o700)
	rows := `{"type":"user","uuid":"u1","parentUuid":null,"promptSource":"typed","message":{"role":"user","content":"one"}}
{"type":"user","uuid":"u2","parentUuid":"u1","promptSource":"typed","message":{"role":"user","content":"two"}}
`
	os.WriteFile(filepath.Join(root, "p", id+".jsonl"), []byte(rows), 0o600)
	h := (&server{root: root, token: "secret", host: "h"}).handler()
	for body, want := range map[string]int{`{"turns":[2],"keys":{"2":"u2"}}`: 200, `{"turns":[2],"keys":{"2":"old"}}`: 422, `{"turns":[2]}`: 422} {
		r := httptest.NewRequest("POST", "/api/sessions/"+id+"/cut", strings.NewReader(body))
		r.Host = "h"
		r.Header.Set("X-Chopper-Token", "secret")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != want {
			t.Errorf("%s: %d %s", body, w.Code, w.Body)
		}
	}
}
