package discover

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/amlun/agentlens/internal/adapter"
)

type File struct {
	Info    os.FileInfo
	Agent   string
	Path    string
	Size    int64
	ModTime time.Time
}

// Scan is the result of looking for session files. Notes describe roots that
// are missing or unreadable; an empty Files slice with no notes means the
// roots existed and contained no supported sessions.
type Scan struct {
	Files []File
	Notes []string
}

// DefaultRoots are the local transcript roots, not global prompt history or
// per-project configuration directories.
func DefaultRoots() ([]string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	claude := os.Getenv("CLAUDE_CONFIG_DIR")
	if claude == "" {
		claude = filepath.Join(home, ".claude")
	}
	return []string{
		filepath.Join(home, ".codex", "sessions"),
		filepath.Join(claude, "projects"),
		filepath.Join(home, ".cursor", "projects"),
	}, nil
}

func Sessions(root string) (Scan, error) {
	var scan Scan
	roots := []struct{ agent, path string }{}
	if root != "" {
		roots = append(roots, struct{ agent, path string }{"", root})
	} else {
		paths, err := DefaultRoots()
		if err != nil {
			scan.Notes = append(scan.Notes, "path unavailable: home directory")
			return scan, nil
		}
		roots = append(roots,
			struct{ agent, path string }{"codex", paths[0]},
			struct{ agent, path string }{"claude", paths[1]},
			struct{ agent, path string }{"cursor", paths[2]},
		)
	}
	for _, r := range roots {
		info, err := os.Stat(r.path)
		if err != nil {
			scan.Notes = append(scan.Notes, fmt.Sprintf("path unavailable: %s: %v", r.path, err))
			continue
		}
		if !info.IsDir() {
			scan.Notes = append(scan.Notes, fmt.Sprintf("path unavailable: %s is not a directory", r.path))
			continue
		}
		err = filepath.WalkDir(r.path, func(path string, entry os.DirEntry, err error) error {
			if err != nil {
				scan.Notes = append(scan.Notes, fmt.Sprintf("path unavailable: %s: %v", path, err))
				if entry != nil && entry.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			// Persisted output is not another conversation. Subagent transcripts,
			// in contrast, contain their own tool evidence and remain discoverable.
			if r.agent == "claude" && entry.IsDir() && entry.Name() == "tool-results" {
				return filepath.SkipDir
			}
			if r.agent == "cursor" && entry.IsDir() {
				relative, relErr := filepath.Rel(r.path, path)
				if relErr == nil && relative != "." {
					depth := len(strings.Split(filepath.ToSlash(relative), "/"))
					if depth == 2 && entry.Name() != "agent-transcripts" {
						return filepath.SkipDir
					}
				}
			}
			if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".jsonl") {
				return nil
			}
			if r.agent == "cursor" && !strings.Contains(filepath.ToSlash(path), "/agent-transcripts/") {
				return nil
			}
			info, statErr := entry.Info()
			if statErr == nil && info.Mode()&os.ModeSymlink != 0 {
				info, statErr = os.Stat(path)
			}
			if statErr != nil {
				scan.Notes = append(scan.Notes, fmt.Sprintf("path unavailable: %s: %v", path, statErr))
				return nil
			}
			if !info.Mode().IsRegular() || info.Size() == 0 {
				return nil
			}
			fileAgent := r.agent
			if fileAgent == "" {
				fileAgent = guess(path)
			}
			if fileAgent != "" {
				scan.Files = append(scan.Files, File{Info: info, Agent: fileAgent, Path: path, Size: info.Size(), ModTime: info.ModTime()})
			}
			return nil
		})
		if err != nil {
			return scan, err
		}
	}
	sort.Slice(scan.Files, func(i, j int) bool { return scan.Files[i].Path < scan.Files[j].Path })
	return scan, nil
}

func guess(path string) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	line, err := bufio.NewReader(f).ReadBytes('\n')
	if err != nil && len(line) == 0 && err != io.EOF {
		return ""
	}
	for _, candidate := range adapter.Adapters() {
		if candidate.Match(path, line) {
			return candidate.Name()
		}
	}
	return ""
}
