package session

// @relation(R-CUT-1, R-CUT-2, R-CUT-3, R-CUT-4, R-CUT-5, R-CUT-6, R-CUT-7, R-CUT-8, R-CUT-9, R-CUT-10, R-SAFE-2, scope=file)

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// Cut says what to leave out of the copy.
type Cut struct {
	Turns   []int `json:"turns"`   // whole turns
	Outputs []int `json:"outputs"` // only the results of tools in these turns
}

// Result describes a cleaned copy.
type Result struct {
	ID       string `json:"id,omitempty"`
	Path     string `json:"path,omitempty"`
	Folder   string `json:"folder"`
	Title    string `json:"title"`
	Removed  int    `json:"removed"`  // estimated tokens
	Thinking int    `json:"thinking"` // answers after the cut that lost their thinking
	Warning  string `json:"warning,omitempty"`
}

const outputNote = "[This output was removed from the context with Chopper.]"

// These rows describe the machine and the rules, not the topic. They stay when their turn is cut,
// because Claude Code sends each of them only once in a session.
var setup = map[string]bool{
	"environment": true, "model": true, "instructions": true, "session_context": true, "date": true,
	"deferred_tools_delta": true, "deferred_tools_record": true, "agent_listing_delta": true,
	"mcp_instructions_delta": true, "skill_listing": true, "credential_org": true,
	"remote_session_change": true, "prompt_snapshot": true, "auto_mode": true, "auto_mode_rules": true,
	"command_permissions": true,
}

// Rows without a uuid are bookkeeping. Most of it describes requests that the copy never made.
var bookkeeping = map[string]bool{"mode": true, "permission-mode": true, "session-owner": true, "agent-name": true}

// Tested is the newest version of Claude Code that continued a copy in a test.
const Tested = "2.1.358"

// Try does everything that Write does, but writes no file.
func (s *Session) Try(c Cut) (*Result, error) {
	r, _, err := s.build(c)
	if err == nil {
		r.ID, r.Path = "", ""
	}
	return r, err
}

// Write makes a copy of the session without the cut parts. The original file is only read.
func (s *Session) Write(c Cut) (*Result, error) {
	res, data, err := s.build(c)
	if err != nil {
		return nil, err
	}
	f, err := os.OpenFile(res.Path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return nil, err
	}
	if _, err = f.Write(data); err == nil {
		err = f.Sync()
	}
	if e := f.Close(); err == nil {
		err = e
	}
	if err != nil {
		os.Remove(res.Path)
		return nil, err
	}
	return res, nil
}

func newer(a, b string) bool {
	x, y := strings.Split(a, "."), strings.Split(b, ".")
	for i := 0; i < len(x) && i < len(y); i++ {
		m, _ := strconv.Atoi(x[i])
		n, _ := strconv.Atoi(y[i])
		if m != n {
			return m > n
		}
	}
	return false
}

func (s *Session) build(c Cut) (*Result, []byte, error) {
	if s.problem != "" {
		return nil, nil, fmt.Errorf("this session cannot be cut safely: %s", s.problem)
	}
	gone, bare := map[int]bool{}, map[int]bool{}
	for _, n := range c.Turns {
		if n < 0 || n >= len(s.Turns) {
			return nil, nil, fmt.Errorf("there is no turn %d, the last one is %d", n, len(s.Turns)-1)
		}
		gone[n] = true
	}
	for _, n := range c.Outputs {
		if n < 0 || n >= len(s.Turns) {
			return nil, nil, fmt.Errorf("there is no turn %d, the last one is %d", n, len(s.Turns)-1)
		}
		bare[n] = !gone[n]
	}
	if len(gone)+len(bare) == 0 {
		return nil, nil, errors.New("nothing was chosen to cut")
	}
	left := 0
	for _, t := range s.Turns {
		if t.Number > 0 && !gone[t.Number] {
			left++
		}
	}
	if left == 0 {
		return nil, nil, errors.New("this would cut every turn, start a new session instead")
	}

	res := &Result{ID: newID(), Folder: s.Folder, Title: s.Title + " (chopped)"}
	if s.Title == "" {
		res.Title = "Chopped session"
	}
	if newer(s.Version, Tested) {
		res.Warning = fmt.Sprintf("this session is from Claude Code %s, and Chopper was tried up to %s. Check the copy before you rely on it.", s.Version, Tested)
	}
	res.Path = filepath.Join(filepath.Dir(s.Path), res.ID+".jsonl")

	parent, removed := map[string]string{}, map[string]bool{}
	for i := range s.rows {
		r := &s.rows[i]
		if r.UUID == "" {
			continue
		}
		parent[r.UUID] = r.Parent
		if r.dead || (gone[r.turn] && !s.stays(r)) || (bare[r.turn] && r.isHookLog()) {
			removed[r.UUID] = true
		}
	}
	up := func(u string) string {
		for removed[u] {
			u = parent[u]
		}
		return u
	}

	// How much was cut before each row, in the order in which Claude reads them.
	// Thinking is bound to everything before it, and the API refuses it after a change. So the
	// thinking after the first cut goes too, and the thinking before it stays.
	before := make(map[int]int, len(s.rows))
	changed, unthink := false, map[int]bool{}
	for i := range s.rows {
		r := &s.rows[i]
		before[r.pos] = res.Removed
		switch {
		case r.dead:
		case removed[r.UUID]:
			res.Removed += s.size(r, "")
			changed = true
		case bare[r.turn] && (r.toolResult || r.bashOutput):
			res.Removed += max(0, s.size(r, Output)-estimate(outputNote))
			changed = true
		case changed && r.Type == "assistant" && r.Message != nil:
			thinks, other := 0, 0
			for _, b := range blocks(r.Message.Content) {
				if isThinking(b.Type) {
					thinks++
				} else {
					other++
				}
			}
			if thinks > 0 {
				res.Thinking++
				unthink[r.pos] = true
				removed[r.UUID] = other == 0
			}
		}
	}

	// The copy keeps the order of the file, in which preserved rows stand before their compaction.
	order := make([]*row, len(s.rows))
	for i := range s.rows {
		order[i] = &s.rows[i]
	}
	sort.Slice(order, func(i, j int) bool { return order[i].pos < order[j].pos })

	var out bytes.Buffer
	for _, r := range order {
		if removed[r.UUID] || (r.UUID == "" && !bookkeeping[r.Type]) {
			continue
		}
		line := r.raw
		var err error
		if bare[r.turn] && (r.toolResult || r.bashOutput) {
			if line, err = withoutOutput(line); err != nil {
				return nil, nil, err
			}
		}
		if unthink[r.pos] {
			if line, err = withoutThinking(line); err != nil {
				return nil, nil, err
			}
		}
		edits := map[string]any{"sessionId": res.ID}
		if r.Parent != "" {
			p := up(r.Parent)
			edits["parentUuid"] = p
			if _, inCopy := parent[p]; !inCopy {
				edits["parentUuid"] = nil // for the first preserved row, Claude Code finds its place through the compaction
			}
		}
		if r.Type == "assistant" && r.Message != nil && r.Message.Usage != nil && before[r.pos] > 0 {
			if edits["message"], err = lowerUsage(line, before[r.pos]); err != nil {
				return nil, nil, err
			}
		}
		if r.Subtype == "compact_boundary" {
			meta, err := patchCompaction(line, func(u string) bool { _, ok := parent[u]; return ok && !removed[u] }, up)
			if err != nil {
				return nil, nil, err
			}
			if meta != nil {
				edits["compactMetadata"] = meta
			}
		}
		if line, err = setKeys(line, edits); err != nil {
			return nil, nil, err
		}
		out.Write(line)
		out.WriteByte('\n')
	}
	title, _ := marshal(map[string]string{"type": "custom-title", "customTitle": res.Title, "sessionId": res.ID})
	out.Write(title)
	out.WriteByte('\n')

	return res, out.Bytes(), nil
}

// stays says which rows of a cut turn are kept.
func (s *Session) stays(r *row) bool {
	if r.Type == "system" && r.Subtype == "compact_boundary" {
		return true
	}
	return r.Type == "attachment" && r.Attachment != nil && setup[r.Attachment.Type]
}

// patchCompaction takes the removed rows out of the list of rows that a compaction preserved.
func patchCompaction(line []byte, inCopy func(string) bool, up func(string) string) (map[string]json.RawMessage, error) {
	var outer struct {
		Meta map[string]json.RawMessage `json:"compactMetadata"`
	}
	if err := json.Unmarshal(line, &outer); err != nil {
		return nil, err
	}
	if outer.Meta["preservedMessages"] == nil && outer.Meta["preservedSegment"] == nil {
		return nil, nil
	}
	var kept struct {
		Anchor string   `json:"anchorUuid"`
		UUIDs  []string `json:"uuids"`
		All    []string `json:"allUuids,omitempty"`
	}
	if raw := outer.Meta["preservedMessages"]; raw != nil {
		if err := json.Unmarshal(raw, &kept); err != nil {
			return nil, err
		}
	}
	filter := func(in []string) (out []string) {
		for _, u := range in {
			if inCopy(u) {
				out = append(out, u)
			}
		}
		return
	}
	kept.Anchor, kept.UUIDs, kept.All = up(kept.Anchor), filter(kept.UUIDs), filter(kept.All)
	if len(kept.UUIDs) == 0 {
		delete(outer.Meta, "preservedMessages")
		delete(outer.Meta, "preservedSegment")
		return outer.Meta, nil
	}
	var err error
	if outer.Meta["preservedMessages"], err = marshal(kept); err != nil {
		return nil, err
	}
	outer.Meta["preservedSegment"], err = marshal(map[string]string{
		"headUuid": kept.UUIDs[0], "anchorUuid": kept.Anchor, "tailUuid": kept.UUIDs[len(kept.UUIDs)-1],
	})
	return outer.Meta, err
}

// isHookLog is a record of what a hook printed. Claude does not read it, but it can repeat the output of a tool.
func (r *row) isHookLog() bool {
	return r.Type == "attachment" && r.Attachment != nil && r.Attachment.Type == "hook_success" && len(r.Rendered) <= 4
}

var plainFields = map[string]bool{
	"parentUuid": true, "isSidechain": true, "promptId": true, "type": true, "message": true, "uuid": true,
	"timestamp": true, "permissionMode": true, "userType": true, "entrypoint": true, "cwd": true, "sessionId": true,
	"session_id": true, "version": true, "gitBranch": true, "slug": true, "sourceToolAssistantUUID": true, "isMeta": true,
}

// withoutOutput replaces the results of tools with a short note and keeps the calls, because
// the API refuses a call without a result.
func withoutOutput(line []byte) ([]byte, error) {
	var all, msg map[string]json.RawMessage
	var bs []map[string]json.RawMessage
	if err := json.Unmarshal(line, &all); err != nil {
		return nil, err
	}
	if err := json.Unmarshal(all["message"], &msg); err != nil {
		return nil, err
	}
	note, _ := marshal(outputNote)
	if msg["content"][0] == '"' { // the output of a command that was typed with "!"
		msg["content"], _ = marshal("<bash-stdout>" + outputNote + "</bash-stdout>")
	} else if err := json.Unmarshal(msg["content"], &bs); err != nil {
		return nil, err
	}
	for _, b := range bs {
		if string(b["type"]) == `"tool_result"` {
			b["content"] = note // also when it is short, because it can be a password
		}
	}
	for k := range all {
		if !plainFields[k] {
			delete(all, k) // toolUseResult, mcpMeta and others can have a second copy of the output
		}
	}
	var err error
	if bs != nil {
		if msg["content"], err = marshal(bs); err != nil {
			return nil, err
		}
	}
	if all["message"], err = marshal(msg); err != nil {
		return nil, err
	}
	return marshal(all)
}

func isThinking(kind string) bool { return kind == "thinking" || kind == "redacted_thinking" }

func withoutThinking(line []byte) ([]byte, error) {
	var outer struct {
		Message json.RawMessage `json:"message"`
	}
	if err := json.Unmarshal(line, &outer); err != nil {
		return nil, err
	}
	var msg struct {
		Content []json.RawMessage `json:"content"`
	}
	if err := json.Unmarshal(outer.Message, &msg); err != nil {
		return nil, err
	}
	var left []json.RawMessage
	for _, raw := range msg.Content {
		var b block
		if err := json.Unmarshal(raw, &b); err != nil {
			return nil, err
		}
		if !isThinking(b.Type) {
			left = append(left, raw)
		}
	}
	message, err := setKeys(outer.Message, map[string]any{"content": left})
	if err != nil {
		return nil, err
	}
	return setKeys(line, map[string]any{"message": json.RawMessage(message)})
}

// lowerUsage returns the message with a smaller count of input tokens. Claude Code reads the count
// of the last answer to decide when a session is full.
func lowerUsage(line []byte, by int) (json.RawMessage, error) {
	var outer struct {
		Message json.RawMessage `json:"message"`
	}
	if err := json.Unmarshal(line, &outer); err != nil {
		return nil, err
	}
	var msg struct {
		Usage map[string]json.RawMessage `json:"usage"`
	}
	if err := json.Unmarshal(outer.Message, &msg); err != nil {
		return nil, err
	}
	lower := func(u map[string]json.RawMessage) {
		left := by
		for _, k := range []string{"cache_read_input_tokens", "cache_creation_input_tokens", "input_tokens"} {
			var n int
			if json.Unmarshal(u[k], &n) != nil || n == 0 {
				continue
			}
			d := min(n, left)
			left -= d
			u[k], _ = marshal(n - d)
		}
	}
	lower(msg.Usage)
	var steps []map[string]json.RawMessage
	if json.Unmarshal(msg.Usage["iterations"], &steps) == nil && len(steps) > 0 {
		for _, u := range steps {
			lower(u)
		}
		var err error
		if msg.Usage["iterations"], err = marshal(steps); err != nil {
			return nil, err
		}
	}
	return setKeys(outer.Message, map[string]any{"usage": msg.Usage})
}

// size estimates the tokens of one row, of one kind or of all.
func (s *Session) size(r *row, k Kind) int {
	measured := s.Measured
	t := Turn{ByKind: map[Kind]int{}}
	s.addParts(&t, r)
	s.Measured = measured
	if k == "" {
		return t.Tokens
	}
	return t.ByKind[k]
}

// setKeys changes values at the top level of a JSON object and leaves every other byte as it is.
func setKeys(line []byte, edits map[string]any) ([]byte, error) {
	dec := json.NewDecoder(bytes.NewReader(line))
	if t, err := dec.Token(); err != nil || t != json.Delim('{') {
		return nil, errors.New("a row is not a JSON object")
	}
	var out bytes.Buffer
	from := 0
	for dec.More() {
		k, err := dec.Token()
		if err != nil {
			return nil, err
		}
		var v json.RawMessage
		if err := dec.Decode(&v); err != nil {
			return nil, err
		}
		key, _ := k.(string)
		if key == "session_id" {
			key = "sessionId"
		}
		val, ok := edits[key]
		if !ok {
			continue
		}
		b, err := marshal(val)
		if err != nil {
			return nil, err
		}
		end := int(dec.InputOffset())
		out.Write(line[from : end-len(v)])
		out.Write(b)
		from = end
	}
	out.Write(line[from:])
	return out.Bytes(), nil
}

func marshal(v any) ([]byte, error) {
	var b bytes.Buffer
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	err := e.Encode(v)
	return bytes.TrimRight(b.Bytes(), "\n"), err
}

func newID() string {
	var b [16]byte
	rand.Read(b[:])
	b[6], b[8] = b[6]&0x0f|0x40, b[8]&0x3f|0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[:4], b[4:6], b[6:8], b[8:10], b[10:])
}

// Command is the shell line that continues the copy.
func (r *Result) Command() string {
	cmd := "claude --resume " + r.ID
	if r.Folder == "" {
		return cmd
	}
	return "cd " + quote(r.Folder) + " && " + cmd
}

func quote(s string) string {
	if strings.IndexFunc(s, func(c rune) bool {
		return !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.ContainsRune("/._-", c))
	}) < 0 {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
