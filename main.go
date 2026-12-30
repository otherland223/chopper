// Chopper shows what fills the context of a Claude Code session and cuts parts out of a copy of it.
package main

// @relation(R-SAFE-3, R-UI-3, R-AGENT-1, R-AGENT-2, scope=file)

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"unicode"

	"github.com/otherland223/chopper/internal/session"
	"github.com/otherland223/chopper/internal/topics"
	"github.com/otherland223/chopper/internal/web"
)

const version = "0.1.0"

//go:embed skill/SKILL.md
var skill string

const usage = `Chopper: a context doctor for Claude Code sessions

  chopper                       open the view in the browser
  chopper list                  list the sessions, the newest first
  chopper show ID               show the turns of a session and their size
      --turn 5                  show what is in this turn
      --find WORD               show only the turns with this word
  chopper topics ID             let Claude group the turns into topics (uses your Claude account)
  chopper cut ID [options]      write a copy of the session without some turns
      --turns 3,5-7             leave out these turns
      --outputs 4,9             keep these turns, but leave out the output of their tools
      --dry-run                 only say what would be left out
  chopper skill                 print the skill that lets Claude propose the turns
  chopper version

ID is a session ID or its first characters, or "current" inside Claude Code.
The original session is never changed. list, show, topics and cut can answer with --json.
Options of the view: --port N (default: a free port), --no-open
`

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "chopper:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	root, err := session.Root()
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	cmd := "view"
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		cmd, args = args[0], args[1:]
	}
	switch cmd {
	case "view":
		fs := flag.NewFlagSet("chopper", flag.ContinueOnError)
		fs.Usage = func() { fmt.Print(usage) }
		port := fs.Int("port", 0, "")
		noOpen := fs.Bool("no-open", false, "")
		if err := fs.Parse(args); err != nil {
			if err == flag.ErrHelp {
				return nil
			}
			return err
		}
		return web.Serve(ctx, root, *port, !*noOpen)
	case "list":
		return list(root, args)
	case "show", "topics", "cut":
		if len(args) == 0 {
			return fmt.Errorf("%s needs a session ID, see: chopper list", cmd)
		}
		id := args[0]
		if id == "current" {
			if id = os.Getenv("CLAUDE_CODE_SESSION_ID"); id == "" {
				return errors.New(`"current" works only inside Claude Code, give a session ID`)
			}
		}
		e, err := session.Find(root, id)
		if err != nil {
			return err
		}
		s, err := session.Load(e.Path)
		if err != nil {
			return err
		}
		if s.Title == "" {
			s.Title = e.Title
		}
		switch cmd {
		case "show":
			return show(s, args[1:])
		case "topics":
			fs := flag.NewFlagSet("topics", flag.ContinueOnError)
			asJSON := fs.Bool("json", false, "answer in JSON")
			if err := fs.Parse(args[1:]); err != nil {
				return err
			}
			ts, err := topics.Group(ctx, s)
			if err != nil {
				return err
			}
			if *asJSON {
				return printJSON(ts)
			}
			for _, t := range ts {
				fmt.Printf("%-40s turns %s\n", clean(t.Name), numbers(t.Turns))
			}
			return nil
		}
		return cut(s, args[1:])
	case "skill":
		fmt.Print(skill)
		return nil
	case "version":
		fmt.Println("chopper", version)
		return nil
	case "help":
		fmt.Print(usage)
		return nil
	}
	return fmt.Errorf("unknown command %q, see: chopper help", cmd)
}

func printJSON(v any) error {
	e := json.NewEncoder(os.Stdout)
	e.SetEscapeHTML(false)
	return e.Encode(v)
}

func list(root string, args []string) error {
	fs := flag.NewFlagSet("list", flag.ContinueOnError)
	asJSON := fs.Bool("json", false, "answer in JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	entries, err := session.List(root)
	if err != nil {
		return err
	}
	if *asJSON {
		return printJSON(entries)
	}
	for _, e := range entries {
		fmt.Printf("%.8s  %8s  %7s  %-24s  %s\n", e.ID, session.Age(e.Changed), thousands(e.Measured), short(filepath.Base(e.Folder), 24), short(e.Title, 70))
	}
	return nil
}

func show(s *session.Session, args []string) error {
	fs := flag.NewFlagSet("show", flag.ContinueOnError)
	asJSON := fs.Bool("json", false, "answer in JSON")
	find := fs.String("find", "", "show only the turns with this word")
	turn := fs.Int("turn", -1, "show what is in this turn")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *turn >= len(s.Turns) {
		return fmt.Errorf("there is no turn %d, the last one is %d", *turn, len(s.Turns)-1)
	}
	if *find != "" && *turn < 0 {
		var found []session.Turn
		for _, n := range s.Find(*find) {
			found = append(found, s.Turns[n])
		}
		s.Turns = found
	}
	s.Clip()
	if *turn >= 0 {
		t := s.Turns[*turn]
		if *asJSON {
			return printJSON(t)
		}
		for _, p := range t.Parts {
			fmt.Printf("== %s %s (%s)\n%s\n\n", p.Kind, clean(p.Label), thousands(p.Tokens), clean(p.Text))
		}
		return nil
	}
	if *asJSON {
		for i := range s.Turns {
			s.Turns[i].Parts = nil // only the table, the contents of one turn come with --turn
		}
		return printJSON(s)
	}
	fmt.Printf("%s\n%s\n%s tokens in the last request, %d compactions\n\n", clean(s.Title), clean(s.Folder), thousands(s.Measured), s.Compacts)
	for _, t := range s.Turns {
		fmt.Printf("%4d  %7s  %7s output  %s\n", t.Number, thousands(t.Tokens), thousands(t.ByKind[session.Output]), short(t.Title, 90))
	}
	return nil
}

func cut(s *session.Session, args []string) error {
	fs := flag.NewFlagSet("cut", flag.ContinueOnError)
	turns := fs.String("turns", "", "turns to leave out, for example 3,5-7")
	asJSON := fs.Bool("json", false, "answer in JSON")
	dry := fs.Bool("dry-run", false, "only say what would be left out")
	outputs := fs.String("outputs", "", "turns whose tool output is left out")
	if err := fs.Parse(args); err != nil {
		return err
	}
	var c session.Cut
	var err error
	if c.Turns, err = parseNumbers(*turns); err != nil {
		return err
	}
	if c.Outputs, err = parseNumbers(*outputs); err != nil {
		return err
	}
	write := s.Write
	if *dry {
		write = s.Try
	}
	r, err := write(c)
	if err != nil {
		return err
	}
	if *asJSON {
		return printJSON(r)
	}
	if r.Warning != "" {
		fmt.Fprintln(os.Stderr, "Warning:", r.Warning)
	}
	if *dry {
		fmt.Printf("This would leave out about %s of %s tokens. Nothing was written.\n", thousands(r.Removed), thousands(s.Measured))
		return nil
	}
	fmt.Printf("About %s tokens are left out. The original session is unchanged.\n", thousands(r.Removed))
	if r.Thinking > 0 {
		fmt.Printf("Claude also loses its hidden thinking in %d places after the cut. The answers stay.\n", r.Thinking)
	}
	fmt.Printf("Continue with:\n\n  %s\n\nOr type in a running session of the same folder: /resume %s\n", r.Command(), r.ID)
	return nil
}

func parseNumbers(s string) ([]int, error) {
	var out []int
	for _, p := range strings.Split(s, ",") {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		a, b, isRange := strings.Cut(p, "-")
		from, err := strconv.Atoi(a)
		to := from
		if err == nil && isRange {
			to, err = strconv.Atoi(b)
		}
		if err != nil || to < from || to-from > 100000 {
			return nil, fmt.Errorf("%q is not a turn or a range of turns", p)
		}
		for n := from; n <= to; n++ {
			out = append(out, n)
		}
	}
	return out, nil
}

// clean removes control characters, because text in a session can come from a web page
// and must not control the terminal.
func clean(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) && r != '\n' && r != '\t' {
			return -1
		}
		return r
	}, s)
}

func numbers(ns []int) string {
	out := make([]string, len(ns))
	for i, n := range ns {
		out[i] = strconv.Itoa(n)
	}
	return strings.Join(out, ",")
}

func thousands(n int) string {
	if n < 1000 {
		return strconv.Itoa(n)
	}
	return fmt.Sprintf("%.1fk", float64(n)/1000)
}

func short(s string, n int) string {
	r := []rune(strings.Join(strings.Fields(clean(s)), " "))
	if len(r) > n {
		return string(r[:n-1]) + "…"
	}
	return string(r)
}
