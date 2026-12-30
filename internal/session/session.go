// Package session reads Claude Code session files and writes cleaned copies of them.
//
// A session is a JSONL file. Rows with a uuid form a chain through parentUuid, and Claude Code
// walks that chain to rebuild the conversation when it resumes a session. Rows before the last
// compaction are no longer part of the context, except those that the compaction names as preserved.
package session

// @relation(R-SEE-2, R-SEE-3, R-FIND-1, scope=file)

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// Kind says who or what put a part of the context there.
type Kind string

const (
	You      Kind = "you"      // typed by a person
	Claude   Kind = "claude"   // text and tool calls of the model
	Output   Kind = "output"   // results of tools
	Extra    Kind = "extra"    // reminders, skills and settings that Claude Code adds
	Summary  Kind = "summary"  // the summary that a compaction left behind
	Incoming Kind = "incoming" // messages from other sessions and background tasks
)

// Part is one piece of a turn.
type Part struct {
	Kind   Kind   `json:"kind"`
	Label  string `json:"label,omitempty"`
	Text   string `json:"text"`
	Tokens int    `json:"tokens"`
}

// Turn is one prompt with everything that followed it. Number 0 is what stands before the first prompt.
type Turn struct {
	Number int          `json:"number"`
	Key    string       `json:"key"` // uuid of the first row, because numbers can change in a running session
	Title  string       `json:"title"`
	Kind   Kind         `json:"kind"`
	Time   string       `json:"time,omitempty"`
	Tokens int          `json:"tokens"`
	Stays  int          `json:"stays"` // tokens of setup that stay when the turn is cut
	ByKind map[Kind]int `json:"byKind"`
	Parts  []Part       `json:"parts,omitempty"`
	rows   []int
}

// Session is the part of a session file that Claude Code would load now.
type Session struct {
	ID       string `json:"id"`
	Path     string `json:"-"`
	Title    string `json:"title"`
	Folder   string `json:"folder"`
	Measured int    `json:"measured"` // tokens of the last request, as the API counted them
	Compacts int    `json:"compacts"`
	Version  string `json:"version"` // of Claude Code, from the newest row
	Turns    []Turn `json:"turns"`
	rows     []row
	problem  string // why this file must not be cut
}

type row struct {
	raw []byte

	Type             string          `json:"type"`
	Subtype          string          `json:"subtype"`
	UUID             string          `json:"uuid"`
	Parent           string          `json:"parentUuid"`
	Sidechain        bool            `json:"isSidechain"`
	Meta             bool            `json:"isMeta"`
	CompactSummary   bool            `json:"isCompactSummary"`
	TranscriptOnly   bool            `json:"isVisibleInTranscriptOnly"`
	PromptSource     string          `json:"promptSource"`
	Origin           *origin         `json:"origin"`
	Timestamp        string          `json:"timestamp"`
	Version          string          `json:"version"`
	Cwd              string          `json:"cwd"`
	CustomTitle      string          `json:"customTitle"`
	AITitle          string          `json:"aiTitle"`
	Message          *message        `json:"message"`
	Attachment       *attachment     `json:"attachment"`
	Rendered         json.RawMessage `json:"rendered"`
	CompactMetadata  *compactMeta    `json:"compactMetadata"`
	APIErrorMessage  bool            `json:"isApiErrorMessage"`
	turn, pos        int
	toolResult, dead bool
	bashOutput       bool
}

type origin struct {
	Kind string `json:"kind"`
}

type message struct {
	Model   string          `json:"model"`
	Content json.RawMessage `json:"content"`
	Usage   *struct {
		Input  int `json:"input_tokens"`
		Create int `json:"cache_creation_input_tokens"`
		Read   int `json:"cache_read_input_tokens"`
	} `json:"usage"`
}

type attachment struct {
	Type   string          `json:"type"`
	Prompt json.RawMessage `json:"prompt"`
	Mode   string          `json:"commandMode"`
}

type compactMeta struct {
	Preserved *struct {
		UUIDs []string `json:"uuids"`
	} `json:"preservedMessages"`
	Segment json.RawMessage `json:"preservedSegment"`
}

type block struct {
	Type    string          `json:"type"`
	ID      string          `json:"id"`
	CallID  string          `json:"tool_use_id"`
	Text    string          `json:"text"`
	Name    string          `json:"name"`
	Input   json.RawMessage `json:"input"`
	Content json.RawMessage `json:"content"`
}

const maxText = 4000 // characters of one part that are kept for display

// Load reads a session file.
func Load(path string) (*Session, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	lines := bytes.Split(data, []byte("\n"))
	s := &Session{Path: path, ID: idOf(path)}

	// Only the rows after the last compaction are decoded, because files can have hundreds of megabytes.
	start := 0
	var preserved map[string]bool
	for i, l := range lines {
		if s.Folder == "" && bytes.Contains(l, []byte(`"cwd"`)) {
			var r row
			if json.Unmarshal(l, &r) == nil {
				s.Folder = r.Cwd
			}
		}
		if !bytes.Contains(l, []byte(`"compact_boundary"`)) {
			continue
		}
		var r row
		if json.Unmarshal(l, &r) != nil || r.Type != "system" || r.Subtype != "compact_boundary" || r.Sidechain {
			continue
		}
		s.Compacts++
		start, preserved, s.problem = i, map[string]bool{}, ""
		if r.CompactMetadata != nil && r.CompactMetadata.Preserved == nil && len(r.CompactMetadata.Segment) > 4 {
			s.problem = "its last compaction has a form that Chopper does not know"
		}
		if r.CompactMetadata != nil && r.CompactMetadata.Preserved != nil {
			for _, u := range r.CompactMetadata.Preserved.UUIDs {
				preserved[u] = true
			}
		}
	}

	var kept []row
	named := false // a title given by a person wins over a generated one
	for i, l := range lines {
		if len(bytes.TrimSpace(l)) == 0 {
			continue
		}
		title := bytes.Contains(l, []byte(`Title"`))
		if i < start && !title && !(len(preserved) > 0 && namesOne(l, preserved)) {
			continue
		}
		r, err := decode(l)
		if err != nil {
			// A running session can be in the middle of its last row, and a crash can leave half a row.
			// If a row of the conversation is missing, liveChain finds the gap.
			continue
		}
		switch r.Type {
		case "custom-title":
			s.Title, named = r.CustomTitle, true
		case "ai-title":
			if !named {
				s.Title = r.AITitle
			}
		}
		if i < start {
			if !preserved[r.UUID] {
				continue
			}
		}
		r.raw, r.pos = l, i
		if r.Version != "" {
			s.Version = r.Version
		}
		if i < start {
			kept = append(kept, r)
		} else {
			s.rows = append(s.rows, r)
		}
	}
	s.arrange(kept)
	if len(s.Turns) == 0 {
		return nil, errors.New("this file has no conversation in it")
	}
	return s, nil
}

// decode reads a row. Of unknown types only the place in the chain is read.
func decode(line []byte) (row, error) {
	var kind struct {
		Type      string `json:"type"`
		UUID      string `json:"uuid"`
		Parent    string `json:"parentUuid"`
		Sidechain bool   `json:"isSidechain"`
	}
	if err := json.Unmarshal(line, &kind); err != nil {
		return row{}, err
	}
	switch kind.Type {
	case "user", "assistant", "attachment", "system", "custom-title", "ai-title":
		var r row
		err := json.Unmarshal(line, &r)
		return r, err
	}
	return row{Type: kind.Type, UUID: kind.UUID, Parent: kind.Parent, Sidechain: kind.Sidechain}, nil
}

func namesOne(line []byte, set map[string]bool) bool {
	const key = `"uuid":"`
	for rest := line; ; {
		i := bytes.Index(rest, []byte(key))
		if i < 0 || len(rest) < i+len(key)+36 {
			return false
		}
		rest = rest[i+len(key):]
		if set[string(rest[:36])] {
			return true
		}
	}
}

func idOf(path string) string {
	return strings.TrimSuffix(filepath.Base(path), ".jsonl")
}

// startsTurn says if a row is a prompt: typed, queued, or sent by another session or a background task.
func (r *row) startsTurn() bool {
	if r.Type != "user" || r.Sidechain || r.toolResult || r.bashOutput || r.CompactSummary || r.Message == nil {
		return false
	}
	if r.PromptSource != "" {
		return true
	}
	if r.Meta || r.TranscriptOnly {
		return false
	}
	text := plain(r.Message.Content)
	return !strings.HasPrefix(text, "<local-command-") && !strings.HasPrefix(text, "[Request interrupted")
}

// arrange puts the rows in the order in which Claude Code reads them and divides them into turns.
func (s *Session) arrange(preserved []row) {
	// The order is: boundary, summary, preserved rows, everything else.
	head := 0
	if len(s.rows) > 0 && s.rows[0].Subtype == "compact_boundary" {
		for i := range s.rows {
			if s.rows[i].CompactSummary {
				head = i + 1
				break
			}
		}
		if head == 0 {
			head = 1
		}
	}
	keptFrom, keptTo := head, head+len(preserved)
	all := append([]row{}, s.rows[:head]...)
	all = append(all, preserved...)
	s.rows = append(all, s.rows[head:]...)

	for i := range s.rows {
		r := &s.rows[i]
		if r.Type == "user" && r.Message != nil {
			for _, b := range blocks(r.Message.Content) {
				r.toolResult = r.toolResult || b.Type == "tool_result"
			}
			text := plain(r.Message.Content)
			r.bashOutput = !r.toolResult && (strings.HasPrefix(text, "<bash-stdout>") || strings.HasPrefix(text, "<bash-stderr>"))
		}
	}
	live := s.liveChain(keptFrom, keptTo)

	turns := []Turn{{ByKind: map[Kind]int{}}}
	now, calls := 0, map[string]int{}
	for i := range s.rows {
		r := &s.rows[i]
		inKept := i >= keptFrom && i < keptTo
		if inKept && i == keptFrom && !r.startsTurn() {
			turns = append(turns, Turn{Number: len(turns), Title: "Kept by the last compaction", Kind: Claude, Time: r.Timestamp, ByKind: map[Kind]int{}})
			now = len(turns) - 1
		}
		if i == keptTo && keptTo > keptFrom {
			now = 0 // what Claude Code adds after a compaction belongs to the start
		}
		if r.startsTurn() {
			text := strings.TrimSpace(plain(r.Message.Content))
			kind := You
			if r.Origin != nil && r.Origin.Kind != "" && r.Origin.Kind != "human" {
				kind, text = Incoming, incomingTitle(text)
			}
			turns = append(turns, Turn{Number: len(turns), Title: firstLine(commandTitle(text)), Kind: kind, Time: r.Timestamp, ByKind: map[Kind]int{}})
			now = len(turns) - 1
			turns[now].rows = append(turns[now].rows, i)
			r.turn = now
			r.dead = !live[r.UUID]
			s.addParts(&turns[now], r)
			continue
		}
		if now == 0 && i >= keptTo && s.Compacts > 0 && !r.Sidechain && (r.Type == "assistant" || r.toolResult) {
			turns = append(turns, Turn{Number: len(turns), Title: "Continued after the compaction", Kind: Claude, Time: r.Timestamp, ByKind: map[Kind]int{}})
			now = len(turns) - 1
			r.dead = !live[r.UUID]
		}
		prompt := now
		if r.Message != nil {
			for _, b := range blocks(r.Message.Content) {
				if b.Type == "tool_use" {
					calls[b.ID] = now
				} else if n, ok := calls[b.CallID]; ok && b.Type == "tool_result" {
					now = n // a call and its result stay together, also when a prompt came between them
				}
			}
		}
		r.turn = now
		r.dead = r.dead || r.Sidechain || (now > 0 && len(turns[now].rows) > 0 && s.rows[turns[now].rows[0]].dead)
		turns[now].rows = append(turns[now].rows, i)
		s.addParts(&turns[now], r)
		now = prompt
	}
	// Turns that were left behind by going back in the conversation are not in the context.
	out := turns[:0]
	for _, t := range turns {
		if t.Number > 0 && len(t.rows) > 0 && s.rows[t.rows[0]].dead {
			continue
		}
		if t.Number == 0 {
			t.Title, t.Kind = "Start of the session", Extra
			if t.ByKind[Summary] > 0 {
				t.Title, t.Kind = "Summary from the last compaction", Summary
			}
		}
		n := len(out)
		for _, i := range t.rows {
			s.rows[i].turn = n
		}
		t.Number = n
		for _, i := range t.rows {
			if t.Key = s.rows[i].UUID; t.Key != "" {
				break
			}
		}
		out = append(out, t)
	}
	s.Turns = out
}

// liveChain walks from the newest row back to the start.
func (s *Session) liveChain(keptFrom, keptTo int) map[string]bool {
	parent := map[string]string{}
	last := ""
	for i := range s.rows {
		r := &s.rows[i]
		if r.UUID == "" || r.Sidechain {
			continue
		}
		parent[r.UUID] = r.Parent
		if i < keptFrom || i >= keptTo {
			last = r.UUID
		}
	}
	live := map[string]bool{}
	for u := last; u != "" && !live[u]; u = parent[u] {
		live[u] = true
		if p := parent[u]; p != "" {
			if _, ok := parent[p]; !ok {
				s.problem = "a row of the conversation is missing, or it goes back to before the last compaction"
			}
		}
	}
	for i := keptFrom; i < keptTo; i++ {
		live[s.rows[i].UUID] = true
	}
	return live
}

func (s *Session) addParts(t *Turn, r *row) {
	if r.dead || r.UUID == "" {
		return
	}
	add := func(k Kind, label, text string, tokens int) {
		if tokens == 0 {
			return
		}
		t.Tokens += tokens
		t.ByKind[k] += tokens
		t.Parts = append(t.Parts, Part{Kind: k, Label: label, Text: text, Tokens: tokens})
	}
	switch r.Type {
	case "attachment":
		if r.Attachment == nil {
			return
		}
		if r.Attachment.Type == "queued_command" {
			text := plain(r.Attachment.Prompt)
			if r.Attachment.Mode == "task-notification" {
				add(Incoming, "background task", text, estimate(text))
				return
			}
			add(You, "sent while Claude worked", text, estimate(text))
			return
		}
		if len(r.Rendered) > 4 {
			text := renderedText(r.Rendered)
			add(Extra, strings.ReplaceAll(r.Attachment.Type, "_", " "), text, estimate(text))
			if setup[r.Attachment.Type] {
				t.Stays += estimate(text)
			}
		}
	case "user":
		if r.Message == nil {
			return
		}
		kind, label := You, ""
		switch {
		case r.CompactSummary:
			kind = Summary
		case r.bashOutput:
			kind = Output
		case r.Origin != nil && r.Origin.Kind != "" && r.Origin.Kind != "human":
			kind, label = Incoming, r.Origin.Kind
		case r.Meta:
			kind = Extra
		}
		for _, b := range blocks(r.Message.Content) {
			switch b.Type {
			case "tool_result":
				text, images := resultText(b.Content)
				add(Output, "", text, estimate(text)+images*imageTokens)
			case "image", "document":
				add(kind, b.Type, "", imageTokens)
			default:
				add(kind, label, b.Text, estimate(b.Text))
			}
		}
	case "assistant":
		if r.Message == nil || r.APIErrorMessage {
			return
		}
		if u := r.Message.Usage; u != nil && u.Input+u.Create+u.Read > 0 {
			s.Measured = u.Input + u.Create + u.Read
		}
		for _, b := range blocks(r.Message.Content) {
			switch b.Type {
			case "text":
				add(Claude, "", b.Text, estimate(b.Text))
			case "tool_use":
				add(Claude, b.Name, string(b.Input), estimate(string(b.Input)))
			}
		}
	}
}

// Clip shortens long parts for the display.
func (s *Session) Clip() {
	for _, t := range s.Turns {
		for i := range t.Parts {
			t.Parts[i].Text = clip(t.Parts[i].Text)
		}
	}
}

// Find returns the turns that have the text in any of their parts, in full length.
func (s *Session) Find(text string) []int {
	found := []int{}
	text = strings.ToLower(text)
	for _, t := range s.Turns {
		for _, p := range t.Parts {
			if strings.Contains(strings.ToLower(p.Text), text) {
				found = append(found, t.Number)
				break
			}
		}
	}
	return found
}

const imageTokens = 1500

// estimate is a rough count. The API is the only one that knows the real number.
func estimate(text string) int { return (len(text) + 3) / 4 }

func blocks(raw json.RawMessage) []block {
	if len(raw) == 0 {
		return nil
	}
	if raw[0] == '"' {
		return []block{{Type: "text", Text: plain(raw)}}
	}
	var bs []block
	_ = json.Unmarshal(raw, &bs)
	return bs
}

func plain(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	if raw[0] == '"' {
		var s string
		_ = json.Unmarshal(raw, &s)
		return s
	}
	var out []string
	var bs []block
	_ = json.Unmarshal(raw, &bs)
	for _, b := range bs {
		if b.Text != "" {
			out = append(out, b.Text)
		}
	}
	return strings.Join(out, "\n")
}

func resultText(raw json.RawMessage) (string, int) {
	images := 0
	if len(raw) > 0 && raw[0] == '[' {
		for _, b := range blocks(raw) {
			if b.Type == "image" {
				images++
			}
		}
	}
	return plain(raw), images
}

func renderedText(raw json.RawMessage) string {
	var rs []struct {
		Content json.RawMessage `json:"content"`
	}
	_ = json.Unmarshal(raw, &rs)
	var out []string
	for _, r := range rs {
		out = append(out, plain(r.Content))
	}
	return strings.Join(out, "\n")
}

func clip(s string) string {
	if len(s) <= maxText {
		return s
	}
	return strings.ToValidUTF8(s[:maxText], "") + fmt.Sprintf("\n… %d more characters", len(s)-maxText)
}

var tags = regexp.MustCompile(`<[^<>]*>`)

// incomingTitle finds the readable part of a message that a program wrote.
func incomingTitle(s string) string {
	if _, rest, ok := strings.Cut(s, "<summary>"); ok {
		s, _, _ = strings.Cut(rest, "</summary>")
	}
	return tags.ReplaceAllString(s, " ")
}

// commandTitle turns the record of a slash command into what was typed.
func commandTitle(s string) string {
	if rest, ok := strings.CutPrefix(s, "<bash-input>"); ok {
		return "! " + strings.TrimSuffix(rest, "</bash-input>")
	}
	_, rest, ok := strings.Cut(s, "<command-name>")
	if !ok {
		return s
	}
	name, _, _ := strings.Cut(rest, "</command-name>")
	_, args, _ := strings.Cut(rest, "<command-args>")
	args, _, _ = strings.Cut(args, "</command-args>")
	return name + " " + args
}

func firstLine(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	r := []rune(s)
	if len(r) > 160 {
		return string(r[:160]) + "…"
	}
	if len(r) == 0 {
		return "(picture)"
	}
	return s
}

// Age is a short form of how long ago t was.
func Age(t time.Time) string {
	d := time.Since(t)
	switch {
	case d < time.Minute:
		return "now"
	case d < time.Hour:
		return fmt.Sprintf("%d min", int(d.Minutes()))
	case d < 48*time.Hour:
		return fmt.Sprintf("%d h", int(d.Hours()))
	}
	return fmt.Sprintf("%d days", int(d.Hours()/24))
}
