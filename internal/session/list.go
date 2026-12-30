package session

// @relation(R-SEE-1, scope=file)

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// Entry is one line in the list of sessions. It is read from the two ends of the file only.
type Entry struct {
	ID       string    `json:"id"`
	Path     string    `json:"-"`
	Title    string    `json:"title"`
	Folder   string    `json:"folder"`
	Changed  time.Time `json:"changed"`
	Size     int64     `json:"size"`
	Measured int       `json:"measured"`
}

// Root is the folder in which Claude Code keeps its sessions.
func Root() (string, error) {
	if d := os.Getenv("CLAUDE_CONFIG_DIR"); d != "" {
		return filepath.Join(d, "projects"), nil
	}
	home, err := os.UserHomeDir()
	return filepath.Join(home, ".claude", "projects"), err
}

// files returns the session files in all project folders whose names begin with the given text.
func files(root, start string) ([]string, error) {
	folders, err := os.ReadDir(root)
	if err != nil {
		return nil, fmt.Errorf("no sessions of Claude Code were found: %w", err)
	}
	var out []string
	for _, d := range folders {
		entries, _ := os.ReadDir(filepath.Join(root, d.Name()))
		for _, e := range entries {
			if strings.HasPrefix(e.Name(), start) && strings.HasSuffix(e.Name(), ".jsonl") {
				out = append(out, filepath.Join(root, d.Name(), e.Name()))
			}
		}
	}
	return out, nil
}

// List finds all sessions, the newest first.
func List(root string) ([]Entry, error) {
	found, err := files(root, "")
	if err != nil {
		return nil, err
	}
	out := []Entry{}
	for _, f := range found {
		if e, ok := peek(f); ok {
			out = append(out, e)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Changed.After(out[j].Changed) })
	return out, nil
}

// Find returns the session whose ID begins with the given text. If a session is in two folders, the newest counts.
func Find(root, id string) (Entry, error) {
	if id == "" || strings.ContainsAny(id, "/\\") {
		return Entry{}, fmt.Errorf("%q is not a session ID", id)
	}
	found, err := files(root, id)
	if err != nil {
		return Entry{}, err
	}
	var best Entry
	ids := map[string]bool{}
	for _, f := range found {
		ids[idOf(f)] = true
		if e, ok := peek(f); ok && e.Changed.After(best.Changed) {
			best = e
		}
	}
	switch {
	case len(ids) > 1:
		return Entry{}, fmt.Errorf("%d sessions begin with %q, give more of the ID", len(ids), id)
	case best.ID == "":
		return Entry{}, fmt.Errorf("no session with a conversation begins with %q", id)
	}
	return best, nil
}

const window = 256 << 10

func peek(path string) (Entry, bool) {
	f, err := os.Open(path)
	if err != nil {
		return Entry{}, false
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || st.Size() == 0 {
		return Entry{}, false
	}
	e := Entry{ID: idOf(path), Path: path, Changed: st.ModTime(), Size: st.Size()}
	buf := make([]byte, window)
	n, _ := io.ReadFull(f, buf)
	first := ""
	e.scan(buf[:n], &first, false)
	folder := e.Folder
	if st.Size() > window {
		n, _ = f.ReadAt(buf, st.Size()-window)
		e.scan(buf[:n], &first, true)
		if folder != "" {
			e.Folder = folder
		}
	}
	if e.Title == "" {
		e.Title = first
	}
	return e, e.Title != "" || e.Measured > 0
}

func (e *Entry) scan(data []byte, first *string, cutStart bool) {
	lines := bytes.Split(data, []byte("\n"))
	if cutStart && len(lines) > 0 {
		lines = lines[1:]
	}
	custom := false
	for _, l := range lines {
		var r row
		if len(l) == 0 || json.Unmarshal(l, &r) != nil || r.Sidechain {
			continue
		}
		if e.Folder == "" {
			e.Folder = r.Cwd
		}
		switch {
		case r.Type == "custom-title":
			e.Title, custom = r.CustomTitle, true
		case r.Type == "ai-title" && !custom:
			e.Title = r.AITitle
		case r.Type == "user" && *first == "" && r.startsTurn():
			*first = firstLine(commandTitle(plain(r.Message.Content)))
		case r.Type == "assistant" && r.Message != nil && r.Message.Usage != nil:
			if u := r.Message.Usage; u.Input+u.Create+u.Read > 0 {
				e.Measured = u.Input + u.Create + u.Read
			}
		}
	}
}
