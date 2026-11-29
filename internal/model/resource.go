package model

import (
	"encoding/json"
	"path/filepath"
	"strings"
)

// ResourceRef preserves the logged spelling separately from lexical identity.
// No filesystem lookup is performed: historical paths need not exist now.
type ResourceRef struct {
	Key, RawPath, ResolvedPath, CWD string
}

type PathResolver struct {
	cwd   string
	scope [3]string
	turns map[string]string
}

func NewPathResolver(s Session) PathResolver {
	r := PathResolver{cwd: s.CWD, scope: [3]string{s.Agent, s.Path, s.ID}, turns: map[string]string{}}
	for _, turn := range s.Turns {
		r.turns[turn.ID] = turn.CWD
	}
	return r
}

func (r PathResolver) Resolve(e Event, touch PathTouch) ResourceRef {
	cwd := r.turns[e.TurnID]
	if strings.TrimSpace(cwd) == "" || cwd == "-" {
		cwd = r.cwd
	}
	if e.Context != nil {
		cwd = e.Context.CWD
	}
	ref := ResourceRef{RawPath: touch.Path, CWD: cwd}
	if filepath.IsAbs(touch.Path) {
		ref.ResolvedPath = filepath.Clean(touch.Path)
	} else if filepath.IsAbs(cwd) && !strings.HasPrefix(touch.Path, "~") {
		ref.ResolvedPath = filepath.Clean(filepath.Join(cwd, touch.Path))
	}
	if ref.ResolvedPath != "" {
		ref.Key = "file:" + ref.ResolvedPath
	} else {
		// Unknown working directories never justify cross-source merging.
		key, _ := json.Marshal([]string{r.scope[0], r.scope[1], r.scope[2], e.TurnID, cwd, touch.Path})
		ref.Key = "unresolved:" + string(key)
	}
	return ref
}
