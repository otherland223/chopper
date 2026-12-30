package session

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
)

const oldID = "11111111-1111-4111-8111-111111111111"

// file builds a session file. Each row is a uuid, its parent and the rest of the JSON object.
type file struct {
	b    strings.Builder
	last string
	n    int
}

func (f *file) row(parent, rest string) string {
	f.n++
	id := fmt.Sprintf("00000000-0000-4000-8000-%012d", f.n)
	p := "null"
	if parent != "" {
		p = `"` + parent + `"`
	}
	fmt.Fprintf(&f.b, `{"parentUuid":%s,"isSidechain":false,%s,"uuid":"%s","sessionId":"%s","cwd":"/work/it's here"}`+"\n", p, rest, id, oldID)
	f.last = id
	return id
}
func (f *file) prompt(text string) string {
	return f.row(f.last, `"type":"user","promptSource":"typed","message":{"role":"user","content":"`+text+`"}`)
}
func (f *file) answer(text string) string {
	return f.row(f.last, `"type":"assistant","message":{"role":"assistant","content":[{"type":"text","text":"`+text+`"}],"usage":{"input_tokens":5,"cache_read_input_tokens":1000}}`)
}
func (f *file) think(sign string) {
	f.row(f.last, `"type":"assistant","message":{"role":"assistant","content":[{"type":"thinking","thinking":"","signature":"`+sign+`"}]}`)
}
func (f *file) tool(id, output string) {
	f.row(f.last, `"type":"assistant","message":{"role":"assistant","content":[{"type":"tool_use","id":"`+id+`","name":"Bash","input":{"command":"ls"}}]}`)
	f.row(f.last, `"type":"user","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"`+id+`","content":"`+output+`"}]},"toolUseResult":{"stdout":"`+output+`"}`)
}
func (f *file) attach(kind, text string) string {
	return f.row(f.last, `"type":"attachment","attachment":{"type":"`+kind+`"},"rendered":[{"content":"`+text+`"}]`)
}
func (f *file) load(t *testing.T) *Session {
	t.Helper()
	p := filepath.Join(t.TempDir(), oldID+".jsonl")
	if err := os.WriteFile(p, []byte(f.b.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func three() *file {
	f := &file{}
	f.prompt("alpha")
	f.attach("environment", "ENV")
	f.answer("answer alpha")
	f.prompt("beta")
	f.tool("t1", strings.Repeat("noise ", 100))
	f.attach("total_tokens_reminder", "REMINDER")
	f.answer("answer beta")
	f.prompt("gamma")
	f.answer("answer gamma")
	f.b.WriteString(`{"type":"api-request-blob","message":"beta","sessionId":"` + oldID + `"}` + "\n")
	return f
}

// write cuts, checks what must hold for every copy, and returns the text of the copy.
func write(t *testing.T, s *Session, c Cut) (string, *Session) {
	t.Helper()
	before, _ := os.ReadFile(s.Path)
	r, err := s.Write(c)
	if err != nil {
		t.Fatal(err)
	}
	after, _ := os.ReadFile(s.Path)
	if !bytes.Equal(before, after) {
		t.Fatal("the original was changed")
	}
	data, err := os.ReadFile(r.Path)
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for i, l := range bytes.Split(bytes.TrimSpace(data), []byte("\n")) {
		var x struct{ UUID, ParentUUID, SessionID string }
		if err := json.Unmarshal(l, &x); err != nil {
			t.Fatalf("line %d: %v", i+1, err)
		}
		if x.SessionID != r.ID {
			t.Errorf("line %d belongs to session %q", i+1, x.SessionID)
		}
		seen[x.UUID] = true
	}
	for _, l := range bytes.Split(bytes.TrimSpace(data), []byte("\n")) {
		var x struct{ ParentUUID string }
		json.Unmarshal(l, &x)
		if x.ParentUUID != "" && !seen[x.ParentUUID] {
			t.Errorf("a row points to %s, which is not in the copy", x.ParentUUID)
		}
	}
	again, err := Load(r.Path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data), again
}

func has(t *testing.T, text string, want bool, words ...string) {
	t.Helper()
	for _, w := range words {
		if strings.Contains(text, w) != want {
			t.Errorf("contains %q: %v, want %v", w, !want, want)
		}
	}
}

// @relation(R-SEE-2, scope=line)
func TestTurns(t *testing.T) {
	s := three().load(t)
	if len(s.Turns) != 4 || s.Turns[2].Title != "beta" || s.Turns[2].ByKind[Output] != 150 || s.Measured != 1005 {
		t.Fatalf("%+v", s)
	}
}

// @relation(R-CUT-1, R-CUT-3, scope=line)
func TestCutMiddleTurn(t *testing.T) {
	text, again := write(t, three().load(t), Cut{Turns: []int{2}})
	has(t, text, false, "beta", "noise", "REMINDER", "api-request-blob")
	has(t, text, true, "alpha", "gamma", "ENV")
	if len(again.Turns) != 3 {
		t.Errorf("%d turns", len(again.Turns))
	}
}

// @relation(R-CUT-4, scope=line)
func TestCutFirstTurnKeepsSetup(t *testing.T) {
	text, _ := write(t, three().load(t), Cut{Turns: []int{1}})
	has(t, text, false, "alpha")
	has(t, text, true, "ENV", "beta", "gamma")
}

// @relation(R-CUT-2, scope=line)
func TestCutOnlyOutput(t *testing.T) {
	text, again := write(t, three().load(t), Cut{Outputs: []int{2}})
	has(t, text, false, "noise")
	has(t, text, true, "beta", `"tool_use_id":"t1"`, outputNote)
	if len(again.Turns) != 4 {
		t.Errorf("%d turns", len(again.Turns))
	}
}

// @relation(R-CUT-2, scope=line)
func TestShortOutputIsCutToo(t *testing.T) {
	f := &file{}
	f.prompt("alpha")
	f.tool("t1", "pw42")
	text, _ := write(t, f.load(t), Cut{Outputs: []int{1}})
	has(t, text, false, "pw42")
}

// @relation(R-CUT-9, scope=line)
func TestThinkingAfterTheCutGoes(t *testing.T) {
	f := &file{}
	for _, n := range []string{"1", "2", "3"} {
		f.prompt("prompt" + n)
		f.think("SIGN" + n)
		f.answer("answer" + n)
	}
	f.row(f.last, `"type":"assistant","message":{"role":"assistant","content":[{"type":"thinking","signature":"SIGN4"},{"type":"text","text":"mixed"}]}`)
	s := f.load(t)
	text, _ := write(t, s, Cut{Turns: []int{2}})
	has(t, text, false, "SIGN2", "SIGN3", "SIGN4")
	has(t, text, true, "SIGN1", "answer3", "mixed")
	text, _ = write(t, s, Cut{Turns: []int{3}}) // nothing follows, so all other thinking stays
	has(t, text, true, "SIGN1", "SIGN2")
}

// @relation(R-AGENT-1, scope=line)
func TestTryWritesNothing(t *testing.T) {
	s := three().load(t)
	r, err := s.Try(Cut{Turns: []int{2}})
	files, _ := filepath.Glob(filepath.Join(filepath.Dir(s.Path), "*"))
	if err != nil || r.Removed == 0 || r.ID != "" || len(files) != 1 {
		t.Errorf("%+v %v %v", r, err, files)
	}
}

// @relation(R-SAFE-2, scope=line)
func TestUnknownVersionIsNamed(t *testing.T) {
	for version, want := range map[string]bool{"2.1.9": false, Tested: false, "2.2.0": true, "10.0.0": true, "": false} {
		s := three().load(t)
		s.Version = version
		r, err := s.Try(Cut{Turns: []int{2}})
		if err != nil || (r.Warning != "") != want {
			t.Errorf("%q: %q %v", version, r.Warning, err)
		}
	}
}

// @relation(R-FIND-1, scope=line)
func TestFindReadsLongText(t *testing.T) {
	f := three()
	f.prompt("delta")
	f.tool("t2", strings.Repeat("x ", maxText)+"Needle")
	s := f.load(t)
	if got := s.Find("needle"); len(got) != 1 || got[0] != 4 {
		t.Error(got)
	}
	s.Clip()
	if n := len(s.Turns[4].Parts[2].Text); n > maxText+60 {
		t.Error(n)
	}
}

// @relation(R-CUT-6, scope=line)
func TestUsageIsLowered(t *testing.T) {
	s := three().load(t)
	_, again := write(t, s, Cut{Turns: []int{2}})
	cut := s.Turns[2].Tokens - s.Turns[2].Stays
	if want := s.Measured - cut; again.Measured != want {
		t.Errorf("%d, want %d", again.Measured, want)
	}
	_, again = write(t, s, Cut{Turns: []int{3}}) // nothing was cut before the last answer that is left
	if again.Measured != s.Measured {
		t.Errorf("%d, want %d", again.Measured, s.Measured)
	}
}

func TestSlashCommandTitle(t *testing.T) {
	f := &file{}
	f.prompt("<command-name>/loop</command-name> <command-message>loop</command-message> <command-args>5m check</command-args>")
	if got := f.load(t).Turns[1].Title; got != "/loop 5m check" {
		t.Error(got)
	}
}

// @relation(R-SEE-3, scope=line)
func TestRewoundTurnIsNotInTheContext(t *testing.T) {
	f := &file{}
	f.prompt("alpha")
	from := f.answer("answer alpha")
	f.prompt("wrong way")
	f.answer("answer wrong")
	f.last = from
	f.prompt("right way")
	f.answer("answer right")
	f.prompt("delta")
	s := f.load(t)
	if len(s.Turns) != 4 {
		t.Fatalf("%d turns", len(s.Turns))
	}
	text, _ := write(t, s, Cut{Turns: []int{3}})
	has(t, text, false, "wrong", "delta")
	has(t, text, true, "right way")
}

func compacted() *file {
	f := &file{}
	f.prompt("ancient")
	f.answer("answer ancient")
	head := f.prompt("kept one")
	mid := f.answer("answer one")
	third := f.prompt("kept two")
	tail := f.answer("answer two")
	anchor := fmt.Sprintf("00000000-0000-4000-8000-%012d", f.n+2)
	f.row("", `"type":"system","subtype":"compact_boundary","compactMetadata":{"trigger":"auto","preservedSegment":{"headUuid":"`+head+`","anchorUuid":"`+anchor+`","tailUuid":"`+tail+
		`"},"preservedMessages":{"anchorUuid":"`+anchor+`","uuids":["`+head+`","`+mid+`","`+third+`","`+tail+`"]}}`)
	f.row(f.last, `"type":"user","isCompactSummary":true,"message":{"role":"user","content":"SUMMARY"}`)
	f.attach("instructions", "RULES")
	f.prompt("new")
	f.answer("answer new")
	return f
}

// @relation(R-SEE-3, R-CUT-5, scope=line)
func TestCompactedSession(t *testing.T) {
	s := compacted().load(t)
	var titles []string
	for _, x := range s.Turns {
		titles = append(titles, x.Title)
	}
	if got := strings.Join(titles, "|"); got != "Summary from the last compaction|kept one|kept two|new" {
		t.Fatal(got)
	}
	text, again := write(t, s, Cut{Turns: []int{1}})
	has(t, text, false, "ancient", "kept one", "answer one")
	has(t, text, true, "SUMMARY", "RULES", "kept two", "new")
	if len(again.Turns) != 3 {
		t.Errorf("%d turns", len(again.Turns))
	}
	text, _ = write(t, s, Cut{Turns: []int{0, 1, 2}})
	has(t, text, false, "SUMMARY", "kept", "preservedMessages")
	has(t, text, true, "RULES", "new")
}

// @relation(R-CUT-3, R-CUT-7, scope=line)
func TestRefused(t *testing.T) {
	s := three().load(t)
	for _, c := range []Cut{{}, {Turns: []int{9}}, {Turns: []int{-1}}, {Outputs: []int{9}}, {Turns: []int{1, 2, 3}}} {
		if r, err := s.Write(c); err == nil {
			t.Errorf("%+v was accepted: %s", c, r.Path)
		}
	}
	if files, _ := filepath.Glob(filepath.Join(filepath.Dir(s.Path), "*")); len(files) != 1 {
		t.Errorf("files were left behind: %v", files)
	}
}

// @relation(R-SEE-3, scope=line)
func TestHalfWrittenLastRow(t *testing.T) {
	f := three()
	f.b.WriteString(`{"type":"user","mess`)
	if s := f.load(t); len(s.Turns) != 4 {
		t.Fatal(len(s.Turns))
	}
}

func TestSetKeysLeavesTheRestAlone(t *testing.T) {
	in := `{"b": 1.0, "sessionId" : "old","x":{"sessionId":"inner","e":"\u00e4<"},"a":[1, 2]}`
	out, err := setKeys([]byte(in), map[string]any{"sessionId": "new"})
	want := strings.Replace(in, `"old"`, `"new"`, 1)
	if err != nil || string(out) != want {
		t.Errorf("%s %v", out, err)
	}
}

// @relation(R-CUT-8, scope=line)
func TestCommandQuotesTheFolder(t *testing.T) {
	r := Result{ID: "x", Folder: "/work/it's here"}
	if got := r.Command(); got != `cd '/work/it'\''s here' && claude --resume x` {
		t.Error(got)
	}
}

// @relation(R-SEE-1, scope=line)
func TestSameSessionInTwoFolders(t *testing.T) {
	root := filepath.Join(t.TempDir(), "[b]")
	for _, d := range []string{"one", "two"} {
		os.MkdirAll(filepath.Join(root, d), 0o700)
		os.WriteFile(filepath.Join(root, d, oldID+".jsonl"), []byte(three().b.String()), 0o600)
	}
	if l, err := List(root); err != nil || len(l) != 2 {
		t.Error(l, err)
	}
	if e, err := Find(root, oldID[:8]); err != nil || e.ID != oldID {
		t.Error(e, err)
	}
}

// @relation(R-SEE-3, scope=line)
func TestUnknownRowInTheChain(t *testing.T) {
	f := &file{}
	f.prompt("alpha")
	f.answer("answer alpha")
	f.row(f.last, `"type":"progress"`)
	f.prompt("beta")
	f.prompt("gamma")
	text, again := write(t, f.load(t), Cut{Turns: []int{3}})
	has(t, text, true, "alpha", "beta")
	if len(again.Turns) != 3 {
		t.Error(len(again.Turns))
	}
}

// @relation(R-CUT-10, scope=line)
func TestGapIsRefused(t *testing.T) {
	f := &file{}
	f.prompt("alpha")
	f.last = "00000000-0000-4000-8000-999999999999"
	f.prompt("beta")
	f.prompt("gamma")
	if _, err := f.load(t).Try(Cut{Turns: []int{2}}); err == nil {
		t.Error("a file with a gap was cut")
	}
	f = compacted()
	text := regexp.MustCompile(`,"preservedMessages":\{[^}]*\}`).ReplaceAllString(f.b.String(), "")
	f.b.Reset()
	f.b.WriteString(text)
	if _, err := f.load(t).Try(Cut{Turns: []int{1}}); err == nil {
		t.Error("an unknown compaction was cut")
	}
}

// @relation(R-CUT-5, scope=line)
func TestWorkAfterACompactionIsItsOwnTurn(t *testing.T) {
	f := &file{}
	f.row("", `"type":"system","subtype":"compact_boundary","compactMetadata":{"trigger":"auto"}`)
	f.row(f.last, `"type":"user","isCompactSummary":true,"message":{"role":"user","content":"SUMMARY"}`)
	f.attach("instructions", "RULES")
	f.tool("t1", "important output")
	f.answer("important result")
	f.prompt("next")
	text, _ := write(t, f.load(t), Cut{Turns: []int{0}})
	has(t, text, false, "SUMMARY")
	has(t, text, true, "RULES", "important output", "important result", "next")
}

// @relation(R-CUT-1, scope=line)
func TestCallAndResultStayTogether(t *testing.T) {
	f := &file{}
	f.prompt("alpha")
	f.row(f.last, `"type":"assistant","message":{"role":"assistant","content":[{"type":"tool_use","id":"t9","name":"Bash","input":{}}]}`)
	f.prompt("steer")
	f.row(f.last, `"type":"user","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"t9","content":"late"}]}`)
	f.answer("fine")
	text, _ := write(t, f.load(t), Cut{Turns: []int{1}})
	has(t, text, false, "t9", "late")
	has(t, text, true, "steer", "fine")
}

// @relation(R-CUT-2, scope=line)
func TestNoSecondCopyOfOutput(t *testing.T) {
	f := &file{}
	f.prompt("alpha")
	f.tool("t1", "SECRET")
	f.row(f.last, `"type":"user","mcpMeta":{"structuredContent":"SECRET"},"message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"t2","content":"SECRET"}]}`)
	f.row(f.last, `"type":"attachment","attachment":{"type":"hook_success","stdout":"SECRET"}`)
	f.row(f.last, `"type":"user","message":{"role":"user","content":"<bash-input>ls</bash-input>"}`)
	f.row(f.last, `"type":"user","message":{"role":"user","content":"<bash-stdout>SECRET</bash-stdout>"}`)
	s := f.load(t)
	if len(s.Turns) != 3 || s.Turns[2].Title != "! ls" || s.Turns[2].ByKind[Output] == 0 {
		t.Fatalf("%+v", s.Turns)
	}
	text, _ := write(t, s, Cut{Outputs: []int{1, 2}})
	has(t, text, false, "SECRET")
}

// TestRealSessions tries a cut on every session of this computer, in memory:
// CHOPPER_REAL=1 go test ./internal/session -run Real -v
func TestRealSessions(t *testing.T) {
	if os.Getenv("CHOPPER_REAL") == "" {
		t.Skip("needs real sessions")
	}
	root, _ := Root()
	list, err := List(root)
	if err != nil {
		t.Fatal(err)
	}
	var cuts, refused atomic.Int32
	var wait sync.WaitGroup
	slots := make(chan bool, 6)
	for _, e := range list {
		wait.Add(1)
		go func() {
			defer wait.Done()
			slots <- true
			defer func() { <-slots }()
			s, err := Load(e.Path)
			if err != nil {
				t.Errorf("%.8s: %v", e.ID, err)
				return
			}
			if s.problem != "" {
				refused.Add(1)
				t.Logf("%.8s: %s", e.ID, s.problem)
				return
			}
			last := len(s.Turns) - 1
			for _, c := range []Cut{{Turns: []int{0}}, {Turns: []int{(last + 1) / 2}}, {Outputs: []int{(last + 1) / 2}}, {Turns: []int{last}}} {
				if last < 2 {
					continue
				}
				_, data, err := s.build(c)
				if err != nil {
					t.Errorf("%.8s %v: %v", e.ID, c, err)
					continue
				}
				cuts.Add(1)
				uuids, calls, results := map[string]bool{}, map[string]bool{}, map[string]bool{}
				var parents []string
				for _, l := range bytes.Split(bytes.TrimSpace(data), []byte("\n")) {
					r, err := decode(l)
					if err != nil {
						t.Errorf("%.8s: %v", e.ID, err)
						continue
					}
					uuids[r.UUID] = true
					parents = append(parents, r.Parent)
					if r.Message == nil {
						continue
					}
					for _, b := range blocks(r.Message.Content) {
						if b.Type == "tool_use" {
							calls[b.ID] = true
						} else if b.Type == "tool_result" {
							results[b.CallID] = true
						}
					}
				}
				for _, p := range parents {
					if p != "" && !uuids[p] {
						t.Errorf("%.8s %v: a parent is missing", e.ID, c)
						break
					}
				}
				for id := range results {
					if !calls[id] {
						t.Errorf("%.8s %v: a result without a call", e.ID, c)
						break
					}
				}
			}
		}()
	}
	wait.Wait()
	t.Logf("%d sessions, %d cuts, %d refused", len(list), cuts.Load(), refused.Load())
}

func TestFindRefusesPatterns(t *testing.T) {
	for _, id := range []string{"", "*", "../x", "[a]"} {
		if _, err := Find(t.TempDir(), id); err == nil {
			t.Errorf("%q was accepted", id)
		}
	}
}
