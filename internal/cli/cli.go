package cli

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/amlun/agentlens/internal/adapter"
	"github.com/amlun/agentlens/internal/analyze"
	"github.com/amlun/agentlens/internal/model"
	htmlrender "github.com/amlun/agentlens/internal/render/html"
	"github.com/amlun/agentlens/internal/render/text"
	"github.com/amlun/agentlens/internal/session"
	"github.com/amlun/agentlens/internal/tail"
)

func Run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		usage(stderr)
		return 2
	}
	switch args[0] {
	case "help", "-h", "--help":
		usage(stdout)
		return 0
	case "list":
		return list(args[1:], stdout, stderr)
	case "inspect":
		return inspect(args[1:], stdout, stderr)
	case "replay":
		return replay(args[1:], stdout, stderr)
	case "watch":
		return watch(args[1:], stdout, stderr)
	default:
		usage(stderr)
		return 2
	}
}

func usage(w io.Writer) {
	fmt.Fprintln(w, `usage:
  agentlens list [--source codex|claude|cursor] [--root PATH]
  agentlens inspect [--turn TURN_ID | --call CALL_ID] [--max-text N] PATH
  agentlens replay [--format text|html] [--out PATH] [--max-text N] PATH
  agentlens watch [--interval 500ms] [--once] [--max-text N] PATH`)
}

func list(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("list", flag.ContinueOnError)
	fs.SetOutput(stderr)
	root := fs.String("root", "", "session root (default: local Codex, Claude Code, and Cursor logs)")
	source := fs.String("source", "", "source filter: codex, claude, or cursor (default: all)")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if fs.NArg() != 0 {
		usage(stderr)
		return 2
	}
	if *source != "" && *source != "codex" && *source != "claude" && *source != "cursor" {
		fmt.Fprintf(stderr, "agentlens: unsupported source %q\n", *source)
		return 2
	}
	listed, err := session.List(*root, time.Now())
	if err != nil {
		fmt.Fprintln(stderr, "agentlens:", err)
		return 1
	}
	for _, note := range listed.Notes {
		fmt.Fprintln(stderr, note)
	}
	count := 0
	for _, file := range listed.Sessions {
		if *source != "" && file.Agent != *source {
			continue
		}
		cwd := file.CWD
		if cwd == "" {
			cwd = "-"
		}
		fmt.Fprintf(stdout, "%-7s %-7s %-8s %8d B  %-24s  %s\n", file.Agent, file.Freshness, file.Activity, file.Size, cwd, file.Path)
		count++
	}
	if count == 0 {
		fmt.Fprintln(stdout, "No supported session files found.")
	}
	return 0
}

func inspect(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("inspect", flag.ContinueOnError)
	fs.SetOutput(stderr)
	maxText := fs.Int("max-text", 180, "maximum characters shown for event text (0 means full)")
	turnID := fs.String("turn", "", "show one turn by turn ID")
	callID := fs.String("call", "", "show one tool call by call ID")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if fs.NArg() != 1 {
		usage(stderr)
		return 2
	}
	if *turnID != "" && *callID != "" {
		fmt.Fprintln(stderr, "agentlens: --turn and --call cannot be used together")
		return 2
	}
	if *maxText < 0 {
		fmt.Fprintln(stderr, "agentlens: --max-text must be 0 or greater")
		return 2
	}
	session, err := load(fs.Arg(0))
	if *turnID == "" && *callID == "" {
		return present(stdout, stderr, session, err, *maxText, text.Render)
	}
	if err != nil {
		return present(stdout, stderr, session, err, *maxText, text.Render)
	}
	var renderErr error
	if *turnID != "" {
		renderErr = text.RenderTurn(stdout, session, *turnID, *maxText)
	} else {
		renderErr = text.RenderTool(stdout, session, *callID, *maxText)
	}
	if renderErr != nil {
		fmt.Fprintln(stderr, "agentlens:", renderErr)
		return 1
	}
	return 0
}

func replay(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("replay", flag.ContinueOnError)
	fs.SetOutput(stderr)
	maxText := fs.Int("max-text", 180, "maximum characters shown for event text (0 means full)")
	format := fs.String("format", "text", "text or html")
	outPath := fs.String("out", "", "write the replay to this path instead of stdout")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if fs.NArg() != 1 {
		usage(stderr)
		return 2
	}
	if *format != "text" && *format != "html" {
		fmt.Fprintf(stderr, "agentlens: unsupported format %q\n", *format)
		return 2
	}
	if *maxText < 0 {
		fmt.Fprintln(stderr, "agentlens: --max-text must be 0 or greater")
		return 2
	}
	source := fs.Arg(0)
	if err := outputAllowed(source, *outPath); err != nil {
		fmt.Fprintln(stderr, "agentlens:", err)
		return 1
	}
	session, err := load(source)
	render := text.Render
	if *format == "html" {
		render = htmlrender.Render
	}
	if *outPath == "" {
		return present(stdout, stderr, session, err, *maxText, render)
	}
	f, createErr := os.Create(*outPath)
	if createErr != nil {
		fmt.Fprintln(stderr, "agentlens:", createErr)
		return 1
	}
	defer f.Close()
	code := present(f, stderr, session, err, *maxText, render)
	if code != 0 {
		return code
	}
	fmt.Fprintf(stdout, "Wrote %s\n", *outPath)
	return 0
}

func watch(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("watch", flag.ContinueOnError)
	fs.SetOutput(stderr)
	interval := fs.Duration("interval", 500*time.Millisecond, "poll interval")
	maxText := fs.Int("max-text", 180, "maximum characters shown per event")
	once := fs.Bool("once", false, "read the current file once and exit")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if fs.NArg() != 1 {
		usage(stderr)
		return 2
	}
	if *interval <= 0 {
		fmt.Fprintln(stderr, "agentlens: --interval must be greater than 0")
		return 2
	}
	if *maxText < 0 {
		fmt.Fprintln(stderr, "agentlens: --max-text must be 0 or greater")
		return 2
	}
	path := fs.Arg(0)
	reader := tail.New(path)
	parser, err := adapter.NewStreamParser(path)
	if err != nil {
		fmt.Fprintln(stderr, "agentlens:", err)
		return 1
	}
	first := true
	fmt.Fprintf(stdout, "Watching %s\n", path)
	for {

		result, err := reader.ReadEach(func(record tail.Record) error {
			if record.Reset || record.Number == 1 {
				next, e := adapter.ParserFor(path, record.Raw)
				if e != nil {
					return e
				}
				parser = next
			}
			_, e := adapter.FeedAt(parser, record.Raw, record.Number, record.Offset, record.End)
			return e
		})
		if err != nil {
			fmt.Fprintln(stderr, "agentlens:", err)
			return 1
		}
		if result.Reset {
			if result.Count == 0 {
				parser, err = adapter.ParserFor(path, nil)
				if err != nil {
					fmt.Fprintln(stderr, "agentlens:", err)
					return 1
				}
			}
			fmt.Fprintln(stdout, "[file reset; replaying current contents]")
		}

		if first || result.Count > 0 || result.Reset {
			session, err := parser.Session()
			changed := parser.TakeChanges()
			if err != nil {
				fmt.Fprintln(stderr, "agentlens:", err)
			}
			if err == nil || len(session.Events) > 0 || len(session.Warnings) > 0 {
				session = analyze.Session(session)
				if renderErr := text.RenderEvents(stdout, changed, *maxText); renderErr != nil {
					fmt.Fprintln(stderr, "agentlens:", renderErr)
					return 1
				}
			}
			first = false
			if *once {
				if err != nil && session.Agent == "" {
					return 1
				}
				return 0
			}
			continue
		}
		if *once {
			return 0
		}
		time.Sleep(*interval)
	}
}

func load(path string) (model.Session, error) {
	return session.Open(path)
}

func present(stdout, stderr io.Writer, session model.Session, err error, maxText int, render func(io.Writer, model.Session, int) error) int {
	if err == nil || len(session.Events) > 0 || len(session.Warnings) > 0 {
		if err != nil {
			session = analyze.Session(session)
		}
		if renderErr := render(stdout, session, maxText); renderErr != nil {
			fmt.Fprintln(stderr, "agentlens:", renderErr)
			return 1
		}
	}
	if err != nil {
		fmt.Fprintln(stderr, "agentlens:", err)
		return 1
	}
	return 0
}

func outputAllowed(source, out string) error {
	if out == "" {
		return nil
	}
	absSource, err := filepath.Abs(source)
	if err != nil {
		return err
	}
	absOut, err := filepath.Abs(out)
	if err != nil {
		return err
	}
	resolvedSource, err := filepath.EvalSymlinks(absSource)
	if err == nil {
		absSource = resolvedSource
	}
	resolvedSourceDir, err := filepath.EvalSymlinks(filepath.Dir(absSource))
	if err == nil {
		absSource = filepath.Join(resolvedSourceDir, filepath.Base(absSource))
	}
	resolvedOutDir, err := filepath.EvalSymlinks(filepath.Dir(absOut))
	if err != nil {
		return fmt.Errorf("cannot resolve output directory %s: %w", filepath.Dir(out), err)
	}
	absOut = filepath.Join(resolvedOutDir, filepath.Base(absOut))
	if sourceInfo, sourceErr := os.Stat(absSource); sourceErr == nil {
		if outInfo, outErr := os.Stat(absOut); outErr == nil && os.SameFile(sourceInfo, outInfo) {
			return fmt.Errorf("refusing to overwrite source log %s", source)
		}
	}
	sourceDir := filepath.Dir(absSource)
	rel, err := filepath.Rel(sourceDir, absOut)
	if err != nil {
		return err
	}
	if rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))) {
		return fmt.Errorf("refusing to write inside source log directory %s", sourceDir)
	}
	return nil
}
