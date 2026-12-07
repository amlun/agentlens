package analyze

import (
	"encoding/json"
	"path/filepath"
	"strings"

	"github.com/amlun/agentlens/internal/model"
)

// workingDirectories resolves request context without scanning every Turn for
// every event. An explicit empty context remains unknown rather than falling
// back to a directory observed elsewhere in the session.
type workingDirectories struct {
	cwd   string
	turns map[string]string
}

func newWorkingDirectories(session model.Session) workingDirectories {
	directories := workingDirectories{cwd: session.CWD, turns: make(map[string]string, len(session.Turns))}
	for _, turn := range session.Turns {
		if _, exists := directories.turns[turn.ID]; !exists && strings.TrimSpace(turn.CWD) != "" && turn.CWD != "-" {
			directories.turns[turn.ID] = turn.CWD
		}
	}
	return directories
}

func (directories workingDirectories) cwdOf(event model.Event) string {
	if event.Context != nil {
		return event.Context.CWD
	}
	if cwd, exists := directories.turns[event.TurnID]; exists {
		return cwd
	}
	return directories.cwd
}

type recoveryContext struct {
	cwd, directoryCommand string
	unknownTurn           string
	requestDirectory      string
}

// recoveryDirectory is shared by the session digest and Turn retry details.
// It only normalizes absolute paths lexically; no historical path is resolved
// against the current filesystem.
func recoveryDirectory(cwd string, event model.Event) (recoveryContext, string) {
	context := recoveryContext{}
	displayCWD := cwd
	tool := event.Tool
	if signature, requestedCWD := shellRequestDirectory(tool); signature != "" {
		context.requestDirectory = signature
		displayCWD = requestedCWD
		if requestedCWD != "" {
			cwd = requestedCWD
		} else {
			// Ambiguous, empty or relative request directories cannot justify
			// recovery across tasks, even with the same session context.
			context.unknownTurn = event.TurnID
		}
	}
	if filepath.IsAbs(cwd) {
		cwd = filepath.Clean(cwd)
	} else {
		// Missing and relative paths cannot establish a shared directory
		// across tasks. Retain legacy matching only inside the same Turn.
		context.unknownTurn = event.TurnID
	}
	context.cwd = cwd
	if !isShellName(tool.Name) {
		return context, displayCWD
	}
	command := commandOf(tool)
	for _, segment := range splitCommand(command) {
		tokens := head(segment.tokens)
		if len(tokens) == 0 {
			continue
		}
		switch strings.ToLower(baseName(tokens[0])) {
		case "cd", "pushd", "popd":
			// Shell control flow and expanded paths cannot establish a shared
			// directory. Only the same request in the same logged cwd can
			// recover a directory-changing compound command. Preserve quoted
			// whitespace because it may distinguish directory names.
			context.directoryCommand = strings.TrimSpace(command)
			return context, displayCWD
		}
	}
	return context, displayCWD
}

// shellRequestDirectory retains the presence and values of explicit directory
// arguments. Different spellings/keys or explicit versus inherited context do
// not establish interchangeable requests. Only a single absolute string is
// safe to display as the requested working directory.
func shellRequestDirectory(tool *model.ToolOperation) (signature, cwd string) {
	if !isShellName(tool.Name) || !strings.HasPrefix(strings.TrimSpace(tool.Input), "{") {
		return "", ""
	}
	var input map[string]json.RawMessage
	if json.Unmarshal([]byte(tool.Input), &input) != nil {
		return "", ""
	}
	var arguments map[string]json.RawMessage
	for _, key := range []string{"workdir", "cwd", "working_directory"} {
		if value, exists := input[key]; exists {
			if arguments == nil {
				arguments = map[string]json.RawMessage{}
			}
			arguments[key] = value
			var path string
			if json.Unmarshal(value, &path) == nil && filepath.IsAbs(path) {
				cwd = path
			}
		}
	}
	if len(arguments) == 0 {
		return "", ""
	}
	if len(arguments) != 1 {
		cwd = ""
	}
	raw, _ := json.Marshal(arguments)
	return string(raw), cwd
}
