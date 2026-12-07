package analyze

import (
	"encoding/json"
	"regexp"
	"sort"
	"strings"

	"github.com/amlun/agentlens/internal/model"
)

const (
	AnalysisVersion = "6"
	// ObjectiveSessionLimit clips the session digest objective.
	ObjectiveSessionLimit = 100
)

// Action categories returned by ClassifyTool.
const (
	CategoryExplore = "explore"
	CategoryMutate  = "mutate"
	CategoryVerify  = "verify"
	CategoryGit     = "git"
	CategoryOther   = "other"
)

type PhaseCounts struct {
	Explore, Mutate, Verify, Git, Other int
}

// Add counts one classified tool. Empty categories are ignored.
func (p *PhaseCounts) Add(category string) {
	switch category {
	case CategoryExplore:
		p.Explore++
	case CategoryMutate:
		p.Mutate++
	case CategoryVerify:
		p.Verify++
	case CategoryGit:
		p.Git++
	case CategoryOther:
		p.Other++
	}
}

type FileImpact struct {
	Path                             string
	ResourceKey, ResolvedPath        string
	Reads, Writes, Deletes, Unknowns int
	Turns                            []int
	Sensitive                        bool
	LastEventID                      string
	LastLine                         uint64
}

type FailureDiagnostic struct {
	EventID, TurnID             string
	TurnIndex                   int
	ToolName, Command, Category string
	Evidence                    string
	Line                        uint64
	Resolved                    bool
	ResolvedByEventID           string
	ResolvedLine                uint64
}

type Digest struct {
	Objective          string
	TotalTools         int
	Phases             PhaseCounts
	FilesModified      int
	FilesRead          int
	VerifyRuns         int
	VerifyPassed       int
	UnresolvedFailures int
	ResolvedFailures   int
	// MutatedAfterVerify: some verify passed, but a mutate tool ran after the
	// last passing verify, so the pass may no longer describe the final state.
	MutatedAfterVerify bool
	Files              []FileImpact
	Failures           []FailureDiagnostic
}

// ComputeDigest aggregates the whole session. It is a pure function of the
// parsed events: it never claims more than the logged commands and exit codes
// show.
func ComputeDigest(s model.Session) Digest {
	d := Digest{Objective: FirstObjective(s.Events, ObjectiveSessionLimit)}
	turnIndex := make(map[string]int, len(s.Turns))
	for i, turn := range s.Turns {
		if _, ok := turnIndex[turn.ID]; !ok {
			turnIndex[turn.ID] = i + 1
		}
	}
	type toolInfo struct {
		event    model.Event
		category string
		key      string
		family   string
		scope    verifyScope
		context  recoveryContext
	}
	var tools []toolInfo
	files := map[string]*FileImpact{}
	resolver := model.NewPathResolver(s)
	directories := newWorkingDirectories(s)
	turnSeen := map[string]map[int]struct{}{}
	for _, event := range s.Events {
		if event.Type != model.ToolEvent || event.Tool == nil || event.Tool.Name == "" {
			continue
		}
		category := ClassifyTool(event.Tool)
		d.TotalTools++
		d.Phases.Add(category)
		if category == CategoryVerify {
			d.VerifyRuns++
			if executionSucceeded(event) {
				d.VerifyPassed++
			}
		}
		context, _ := recoveryDirectory(directories.cwdOf(event), event)
		info := toolInfo{event: event, category: category, key: recoveryKey(event.Tool), context: context}
		if category == CategoryVerify {
			info.family = verifyFamily(commandOf(event.Tool))
			if info.family != "" {
				info.scope = verifyScopeOf(commandOf(event.Tool))
			}
		}
		tools = append(tools, info)

		idx := turnIndex[event.TurnID]
		type touchKey struct {
			resource  string
			direction model.PathDirection
		}
		seenTouches := map[touchKey]struct{}{}
		for _, touch := range touchesOf(event.Tool) {
			ref := resolver.Resolve(event, touch)
			key := touchKey{ref.Key, touch.Direction}
			if _, seen := seenTouches[key]; seen {
				continue
			}
			seenTouches[key] = struct{}{}
			f := files[ref.Key]
			if f == nil {
				f = &FileImpact{Path: touch.Path, ResourceKey: ref.Key, ResolvedPath: ref.ResolvedPath, Sensitive: IsSensitivePath(touch.Path)}
				files[ref.Key] = f
				turnSeen[ref.Key] = map[int]struct{}{}
			}
			switch touch.Direction {
			case model.PathRead:
				f.Reads++
			case model.PathWrite:
				f.Writes++
			case model.PathDelete:
				f.Deletes++
			default:
				f.Unknowns++
			}
			if idx > 0 {
				if _, ok := turnSeen[ref.Key][idx]; !ok {
					turnSeen[ref.Key][idx] = struct{}{}
					f.Turns = append(f.Turns, idx)
				}
			}
			f.LastEventID = event.ID
			f.LastLine = event.Source.Line
			// Keep the spelling corresponding to the latest evidence jump.
			f.Path = touch.Path
		}
	}

	// Failure recovery. A later succeeded event resolves an earlier failure only
	// for the exact same normalized command, or for a same-family verify run
	// that is repo-wide (a superset) or names the same target package/path.
	// Both requests must share a working directory. Explicit directory-changing
	// shell requests also require an identical command; their scope is unknown.
	succeeded := map[recoveryContext]successIndex{}
	lastVerifyPass := -1
	for i, info := range tools {
		if toolStillRunning(info.event.Tool) || !operationSucceeded(info.event) || (info.category == CategoryVerify && !executionSucceeded(info.event)) {
			continue
		}
		idx, exists := succeeded[info.context]
		if !exists {
			idx = successIndex{byKey: map[string][]int{}, repoWide: map[string][]int{}, byTarget: map[string][]int{}}
			succeeded[info.context] = idx
		}
		idx.add(i, info.key, info.family, info.scope)
		if info.category == CategoryVerify {
			lastVerifyPass = i
		}
	}
	if d.VerifyPassed > 0 && lastVerifyPass >= 0 {
		for _, info := range tools[lastVerifyPass+1:] {
			if info.category == CategoryMutate {
				d.MutatedAfterVerify = true
				break
			}
		}
	}
	var failures []FailureDiagnostic
	for i, info := range tools {
		event := info.event
		if event.Tool.State != model.Failed {
			continue
		}
		failure := FailureDiagnostic{
			EventID: event.ID, TurnID: event.TurnID, TurnIndex: turnIndex[event.TurnID],
			ToolName: event.Tool.Name, Command: displayCommand(event.Tool), Category: info.category,
			Evidence: event.Tool.StateEvidence, Line: event.Source.Line,
		}
		best := succeeded[info.context].firstAfter(i, info.key, info.family, info.scope)
		if best >= 0 {
			by := tools[best].event
			failure.Resolved = true
			failure.ResolvedByEventID = by.ID
			failure.ResolvedLine = by.Source.Line
			if by.Tool.ResultLine > 0 {
				failure.ResolvedLine = by.Tool.ResultLine
			}
			d.ResolvedFailures++
		} else {
			d.UnresolvedFailures++
		}
		failures = append(failures, failure)
	}
	d.Failures = failures

	var modified, reads []FileImpact
	for _, f := range files {
		sort.Ints(f.Turns)
		switch {
		case f.Writes+f.Deletes > 0:
			modified = append(modified, *f)
		default:
			if f.Reads > 0 {
				d.FilesRead++
			}
			reads = append(reads, *f)
		}
	}
	d.FilesModified = len(modified)
	sort.Slice(modified, func(i, j int) bool {
		a, b := modified[i], modified[j]
		if a.Writes+a.Deletes != b.Writes+b.Deletes {
			return a.Writes+a.Deletes > b.Writes+b.Deletes
		}
		if a.LastLine != b.LastLine {
			return a.LastLine > b.LastLine
		}
		return a.Path < b.Path
	})
	sort.Slice(reads, func(i, j int) bool {
		a, b := reads[i], reads[j]
		if a.Reads+a.Unknowns != b.Reads+b.Unknowns {
			return a.Reads+a.Unknowns > b.Reads+b.Unknowns
		}
		if a.LastLine != b.LastLine {
			return a.LastLine > b.LastLine
		}
		return a.Path < b.Path
	})
	all := append(modified, reads...)
	d.Files = all
	return d
}

func executionSucceeded(event model.Event) bool {
	if event.Tool != nil && event.Tool.Outcome != nil && !event.Tool.Outcome.SuccessfulExecution() {
		return false
	}
	return operationSucceeded(event)
}

func operationSucceeded(event model.Event) bool {
	tool := event.Tool
	if tool == nil || tool.State != model.Succeeded || (tool.Outcome == nil && tool.StateEvidence == "用户已允许") {
		return false
	}
	if tool.Outcome != nil {
		outcome := tool.Outcome
		if outcome.OperationState() != model.Succeeded || (outcome.Kind != model.OutcomeExecution && outcome.Kind != model.OutcomeTool) {
			return false
		}
		if outcome.Kind == model.OutcomeExecution && !outcome.SuccessfulExecution() {
			return false
		}
		if outcome.Kind == model.OutcomeTool && outcome.EvidenceKind != model.EvidenceToolResult {
			return false
		}
		if outcome.Execution != nil && !outcome.Execution.SuccessfulExecution() {
			return false
		}
	}
	// A request with a paired successful execution result is valid evidence,
	// even when the log has no separate runtime projection of the command.
	return event.Projection() != "request" || tool.ResultLine > 0
}

// FirstObjective returns the first real user request in events, whitespace
// collapsed and clipped to limit runes.
func FirstObjective(events []model.Event, limit int) string {
	for _, event := range events {
		if event.Type != model.UserMessage {
			continue
		}
		if text := ObjectiveText(event.Text, limit); text != "" {
			return text
		}
	}
	return ""
}

var injectedPrefixes = []string{"<environment_context", "<user_instructions", "<instructions", "# agents.md", "<permissions"}

// ObjectiveText collapses whitespace and clips to limit runes. Context that
// Codex injects as a user-role message is not a task request and yields "".
func ObjectiveText(text string, limit int) string {
	text = strings.Join(strings.Fields(text), " ")
	if text == "" {
		return ""
	}
	lower := strings.ToLower(text)
	for _, prefix := range injectedPrefixes {
		if strings.HasPrefix(lower, prefix) {
			return ""
		}
	}
	return ClipRunes(text, limit)
}

// ClipRunes clips to at most limit runes, ending in an ellipsis when clipped.
func ClipRunes(text string, limit int) string {
	if limit <= 0 {
		return text
	}
	runes := []rune(text)
	if len(runes) <= limit {
		return text
	}
	return string(runes[:limit-1]) + "…"
}

// ---- tool classification ----

// ClassifyTool maps one tool operation to explore, mutate, verify, git or
// other. It returns "" for an operation with no name (a bare result record).
func ClassifyTool(tool *model.ToolOperation) string {
	if tool == nil || tool.Name == "" {
		return ""
	}
	switch tool.Name {
	case "file_change":
		return CategoryMutate
	case "image_view":
		return CategoryExplore
	}
	if !isShellName(tool.Name) {
		switch normalizeName(tool.Name) {
		case "read", "grep", "glob", "view", "search", "ls", "listdir", "readfile", "codebasesearch", "filesearch", "listdirectory":
			return CategoryExplore
		case "websearch", "webopenpage", "webfindinpage", "browsersearch", "browseropenpage":
			// Cursor/Codex web extensions are read-only research operations.
			return CategoryExplore
		case "write", "edit", "strreplace", "applypatch", "patch", "delete", "create", "multiedit", "writefile", "editfile", "strreplaceeditor", "notebookedit":
			return CategoryMutate
		}
		return CategoryOther
	}
	result := classifyCommand(commandOf(tool))
	if result == CategoryOther && len(tool.Paths) > 0 {
		allRead := true
		for _, touch := range tool.Paths {
			if touch.Direction != model.PathRead {
				allRead = false
				break
			}
		}
		if allRead {
			return CategoryExplore
		}
	}
	return result
}

func normalizeName(name string) string {
	name = strings.ToLower(name)
	name = strings.ReplaceAll(name, "_", "")
	name = strings.ReplaceAll(name, "-", "")
	return strings.ReplaceAll(name, ".", "")
}

func isShellName(name string) bool {
	lower := strings.ToLower(name)
	switch lower {
	case "bash", "zsh", "sh", "exec", "shell", "exec_command", "shell_command", "local_shell", "run_terminal_cmd", "run_command":
		return true
	}
	return strings.HasPrefix(lower, "shell") || strings.HasPrefix(lower, "exec_")
}

// commandOf returns the shell command with any wrapper removed.
func commandOf(tool *model.ToolOperation) string {
	if tool == nil || !isShellName(tool.Name) {
		return ""
	}
	input := strings.TrimSpace(tool.Input)
	if input == "" {
		return ""
	}
	switch input[0] {
	case '{':
		var obj map[string]any
		if json.Unmarshal([]byte(input), &obj) != nil {
			return ""
		}
		for _, key := range []string{"command", "cmd", "script"} {
			switch v := obj[key].(type) {
			case string:
				return unwrapShell(v)
			case []any:
				return unwrapArgv(stringsOf(v))
			}
		}
		return ""
	case '[':
		var arr []any
		if json.Unmarshal([]byte(input), &arr) != nil {
			return unwrapShell(input)
		}
		return unwrapArgv(stringsOf(arr))
	case '"':
		var s string
		if json.Unmarshal([]byte(input), &s) == nil {
			return unwrapShell(s)
		}
	}
	return unwrapShell(input)
}

func stringsOf(items []any) []string {
	out := make([]string, 0, len(items))
	for _, item := range items {
		if text, ok := item.(string); ok {
			out = append(out, text)
		}
	}
	return out
}

var shellBins = map[string]bool{"zsh": true, "bash": true, "sh": true, "dash": true, "fish": true, "ksh": true}

func isCFlag(token string) bool {
	return len(token) >= 2 && token[0] == '-' && token[1] != '-' && strings.HasSuffix(token, "c") && strings.Trim(token[1:], "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ") == ""
}

func unwrapArgv(argv []string) string {
	if len(argv) >= 3 && shellBins[baseName(argv[0])] {
		for i := 1; i < len(argv)-1 && strings.HasPrefix(argv[i], "-"); i++ {
			if isCFlag(argv[i]) {
				return unwrapShell(argv[i+1])
			}
		}
	}
	return unwrapShell(strings.Join(argv, " "))
}

var shellWrapper = regexp.MustCompile(`(?s)^\s*(?:\S*/)?(?:zsh|bash|sh|dash|fish|ksh)\s+(?:-[A-Za-z]+\s+)*-[A-Za-z]*c\s+(.+)$`)

func unwrapShell(text string) string {
	text = strings.TrimSpace(text)
	for i := 0; i < 3; i++ {
		m := shellWrapper.FindStringSubmatch(text)
		if m == nil {
			break
		}
		text = stripOuterQuotes(strings.TrimSpace(m[1]))
	}
	return text
}

func stripOuterQuotes(text string) string {
	if len(text) < 2 {
		return text
	}
	q := text[0]
	if (q != '\'' && q != '"') || text[len(text)-1] != q {
		return text
	}
	inner := text[1 : len(text)-1]
	if q == '\'' {
		if strings.Contains(inner, "'") {
			return text
		}
		return inner
	}
	for i := 0; i < len(inner); i++ {
		switch inner[i] {
		case '\\':
			i++
		case '"':
			return text
		}
	}
	return strings.ReplaceAll(inner, `\"`, `"`)
}

type segment struct {
	tokens   []string
	redirect bool
}

// splitCommand splits a shell line into simple commands on && || ; | & and
// newlines, honouring quotes. Output redirections other than /dev/null and fd
// duplication such as 2>&1 mark the segment as writing.
func splitCommand(command string) []segment {
	r := []rune(command)
	var (
		segs    []segment
		cur     segment
		tok     []rune
		inTok   bool
		quote   rune
		heredoc string
		flush   = func() {
			if inTok {
				cur.tokens = append(cur.tokens, string(tok))
			}
			tok, inTok = nil, false
		}
		endSeg = func() {
			flush()
			if len(cur.tokens) > 0 || cur.redirect {
				segs = append(segs, cur)
			}
			cur = segment{}
		}
	)
	for i := 0; i < len(r); i++ {
		c := r[i]
		if quote != 0 {
			switch {
			case c == quote:
				quote = 0
			case quote == '"' && c == '\\' && i+1 < len(r):
				i++
				tok = append(tok, r[i])
			default:
				tok = append(tok, c)
			}
			inTok = true
			continue
		}
		switch c {
		case '\'', '"':
			quote = c
			inTok = true
		case '\\':
			if i+1 < len(r) {
				i++
				tok = append(tok, r[i])
				inTok = true
			}
		case ' ', '\t', '\r':
			flush()
		case '\n':
			endSeg()
			if heredoc != "" {
				i = skipHeredoc(r, i+1, heredoc) - 1
				heredoc = ""
			}
		case ';':
			endSeg()
		case '&':
			switch {
			case i+1 < len(r) && r[i+1] == '&':
				i++
				endSeg()
			case i+1 < len(r) && r[i+1] == '>':
				i++
				i = readRedirect(r, i, &cur)
			default:
				endSeg()
			}
		case '|':
			if i+1 < len(r) && r[i+1] == '|' {
				i++
			}
			endSeg()
		case '(':
			if inTok {
				tok = append(tok, c)
			}
		case ')':
			if inTok && strings.ContainsRune(string(tok), '(') {
				tok = append(tok, c)
			} else if inTok {
				flush()
			}
		case '<':
			if i+1 < len(r) && r[i+1] == '<' && !(i+2 < len(r) && r[i+2] == '<') {
				flush()
				j := i + 2
				if j < len(r) && r[j] == '-' {
					j++
				}
				for j < len(r) && (r[j] == ' ' || r[j] == '\t') {
					j++
				}
				word, end := readWord(r, j)
				heredoc = strings.Trim(word, `'"`)
				i = end - 1
				continue
			}
			tok = append(tok, c)
			inTok = true
		case '>':
			// A bare fd number before > ("2>") is not an argument.
			if inTok && allDigits(tok) {
				tok, inTok = nil, false
			} else {
				flush()
			}
			i = readRedirect(r, i, &cur)
		default:
			tok = append(tok, c)
			inTok = true
		}
	}
	endSeg()
	return segs
}

func allDigits(r []rune) bool {
	if len(r) == 0 {
		return false
	}
	for _, c := range r {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

// readRedirect handles a '>' at r[i] and returns the index of the last rune it
// consumed.
func readRedirect(r []rune, i int, seg *segment) int {
	j := i + 1
	if j < len(r) && r[j] == '>' {
		j++
	}
	if j < len(r) && r[j] == '&' {
		j++
		for j < len(r) && (r[j] >= '0' && r[j] <= '9' || r[j] == '-') {
			j++
		}
		return j - 1
	}
	for j < len(r) && (r[j] == ' ' || r[j] == '\t') {
		j++
	}
	word, end := readWord(r, j)
	if word != "/dev/null" {
		seg.redirect = true
	}
	return end - 1
}

func readWord(r []rune, start int) (string, int) {
	var out []rune
	var quote rune
	j := start
	for ; j < len(r); j++ {
		c := r[j]
		if quote != 0 {
			if c == quote {
				quote = 0
			} else {
				out = append(out, c)
			}
			continue
		}
		if c == '\'' || c == '"' {
			quote = c
			continue
		}
		if strings.ContainsRune(" \t\r\n;|&<>", c) {
			break
		}
		out = append(out, c)
	}
	return string(out), j
}

func skipHeredoc(r []rune, start int, delim string) int {
	i := start
	for i < len(r) {
		end := i
		for end < len(r) && r[end] != '\n' {
			end++
		}
		line := strings.TrimSpace(string(r[i:end]))
		if end < len(r) {
			end++
		}
		i = end
		if line == delim {
			break
		}
	}
	return i
}

var envAssign = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*=`)

// head strips env assignments and transparent wrappers (sudo, npx, env ...).
func head(tokens []string) []string {
	for len(tokens) > 0 {
		switch {
		case envAssign.MatchString(tokens[0]):
			tokens = tokens[1:]
		default:
			switch baseName(tokens[0]) {
			case "sudo", "time", "nohup", "command", "builtin", "npx", "pnpx", "bunx", "env", "exec":
				rest := tokens[1:]
				for len(rest) > 0 && (strings.HasPrefix(rest[0], "-") || envAssign.MatchString(rest[0])) {
					rest = rest[1:]
				}
				if len(rest) == 0 {
					return tokens
				}
				tokens = rest
			default:
				return tokens
			}
		}
	}
	return tokens
}

func isNeutral(name string) bool {
	switch name {
	case "cd", "pushd", "popd", "export", "unset", "set", "true", "false", ":":
		return true
	}
	return false
}

var categoryRank = map[string]int{CategoryOther: 1, CategoryExplore: 2, CategoryGit: 3, CategoryVerify: 4, CategoryMutate: 5}

func classifyCommand(command string) string {
	best := ""
	for _, seg := range splitCommand(command) {
		tokens := head(seg.tokens)
		category := ""
		switch {
		case seg.redirect:
			category = CategoryMutate
		case len(tokens) == 0:
			continue
		case isNeutral(baseName(tokens[0])):
			continue
		default:
			category = classifySimple(tokens)
		}
		if categoryRank[category] > categoryRank[best] {
			best = category
		}
	}
	if best == "" {
		return CategoryOther
	}
	return best
}

var (
	exploreCmds = setOf("ls", "cat", "head", "tail", "less", "more", "rg", "grep", "egrep", "fgrep", "ack", "find", "fd", "tree",
		"wc", "stat", "file", "which", "whereis", "type", "pwd", "echo", "printf", "env", "printenv", "uname", "ps", "sed",
		"awk", "jq", "yq", "sort", "uniq", "cut", "tr", "diff", "du", "df", "nl", "realpath", "dirname", "basename", "readlink", "whoami", "date")
	mutateCmds  = setOf("rm", "mv", "cp", "mkdir", "rmdir", "touch", "chmod", "chown", "ln", "tee", "patch", "apply_patch")
	perlInPlace = regexp.MustCompile(`^-[A-Za-z]*i`)
	sedInPlace  = regexp.MustCompile(`^-[A-Za-z]*i`)
)

func setOf(items ...string) map[string]bool {
	out := make(map[string]bool, len(items))
	for _, item := range items {
		out[item] = true
	}
	return out
}

func hasFlag(tokens []string, match func(string) bool) bool {
	for _, token := range tokens {
		if strings.HasPrefix(token, "-") && match(token) {
			return true
		}
	}
	return false
}

func classifySimple(tokens []string) string {
	name := baseName(tokens[0])
	args := tokens[1:]
	switch name {
	case "go":
		switch firstArg(args) {
		case "test", "build", "vet":
			return CategoryVerify
		case "get":
			return CategoryMutate
		case "mod":
			if len(args) > 1 && args[1] == "tidy" {
				return CategoryMutate
			}
		}
		return CategoryOther
	case "npm", "pnpm", "yarn", "bun":
		return classifyJSPackage(name, args)
	case "git":
		return classifyGit(args)
	case "sed":
		if hasFlag(args, func(t string) bool {
			return t == "--in-place" || strings.HasPrefix(t, "--in-place=") || (!strings.HasPrefix(t, "--") && sedInPlace.MatchString(t))
		}) {
			return CategoryMutate
		}
		return CategoryExplore
	case "perl":
		if hasFlag(args, func(t string) bool { return !strings.HasPrefix(t, "--") && perlInPlace.MatchString(t) }) {
			return CategoryMutate
		}
		return CategoryOther
	case "find":
		for _, arg := range args {
			if arg == "-delete" {
				return CategoryMutate
			}
		}
		return CategoryExplore
	case "python", "python3":
		if len(args) >= 2 && args[0] == "-m" {
			switch args[1] {
			case "pytest", "mypy", "ruff", "unittest":
				return CategoryVerify
			}
		}
		return CategoryOther
	}
	if mutateCmds[name] {
		return CategoryMutate
	}
	if segmentFamily(tokens) != "" {
		if hasFlag(args, func(t string) bool { return t == "--fix" || t == "--write" || t == "-w" }) {
			return CategoryMutate
		}
		return CategoryVerify
	}
	if exploreCmds[name] {
		return CategoryExplore
	}
	return CategoryOther
}

func firstArg(args []string) string {
	for _, arg := range args {
		if !strings.HasPrefix(arg, "-") {
			return arg
		}
	}
	return ""
}

func classifyJSPackage(manager string, args []string) string {
	sub := firstArg(args)
	switch sub {
	case "install", "i", "ci", "add", "uninstall", "remove", "update", "upgrade":
		return CategoryMutate
	}
	if segmentFamily(append([]string{manager}, args...)) != "" {
		return CategoryVerify
	}
	return CategoryOther
}

func classifyGit(args []string) string {
	sub := ""
	for i := 0; i < len(args); i++ {
		switch {
		case args[i] == "-C" || args[i] == "-c" || args[i] == "--git-dir" || args[i] == "--work-tree":
			i++
		case strings.HasPrefix(args[i], "-"):
		default:
			sub = args[i]
			args = args[i+1:]
			i = len(args)
		}
	}
	switch sub {
	case "status", "diff", "log", "show", "rev-parse", "ls-files", "blame", "grep", "ls-tree", "cat-file", "describe", "shortlog", "reflog":
		return CategoryExplore
	case "branch":
		if hasFlag(args, func(t string) bool {
			return t == "-d" || t == "-D" || t == "-m" || t == "-M" || t == "--delete" || t == "--move"
		}) {
			return CategoryMutate
		}
		return CategoryExplore
	case "add", "commit", "push", "pull", "fetch", "merge", "rebase", "cherry-pick", "stash", "tag":
		return CategoryGit
	case "checkout", "switch", "reset", "restore", "clean":
		return CategoryMutate
	}
	return CategoryOther
}

// verifyFamily names the test/build/lint runner a command invokes, or "" when
// no segment is a verify command. Commands in one family are treated as the
// same check when matching a failure to a later success.
func verifyFamily(command string) string {
	for _, seg := range splitCommand(command) {
		tokens := head(seg.tokens)
		if len(tokens) == 0 {
			continue
		}
		if family := segmentFamily(tokens); family != "" {
			return family
		}
	}
	return ""
}

func segmentFamily(tokens []string) string {
	name := baseName(tokens[0])
	args := tokens[1:]
	switch name {
	case "go":
		switch sub := firstArg(args); sub {
		case "test", "build", "vet":
			return "go " + sub
		}
	case "npm", "pnpm", "yarn", "bun":
		sub := firstArg(args)
		if sub == "run" || sub == "run-script" {
			rest := args
			for len(rest) > 0 && rest[0] != sub {
				rest = rest[1:]
			}
			if len(rest) > 1 {
				sub = firstArg(rest[1:])
			} else {
				sub = ""
			}
		} else if sub == "exec" || sub == "dlx" {
			return segmentFamilyAfter(args, sub)
		}
		return scriptFamily(sub)
	case "vitest", "jest":
		return "js-test"
	case "vite":
		if firstArg(args) == "build" {
			return "js-build"
		}
	case "tsc":
		return "tsc"
	case "eslint", "biome":
		return "js-lint"
	case "pytest", "py.test":
		return "pytest"
	case "cargo":
		switch sub := firstArg(args); sub {
		case "test", "check", "build", "clippy":
			return "cargo " + sub
		}
	case "golangci-lint", "ruff", "mypy":
		return name
	case "make":
		for _, arg := range args {
			switch arg {
			case "test", "check", "build":
				return "make " + arg
			}
		}
	case "python", "python3":
		if len(args) >= 2 && args[0] == "-m" {
			switch args[1] {
			case "pytest":
				return "pytest"
			case "mypy", "ruff":
				return args[1]
			}
		}
	}
	return ""
}

func segmentFamilyAfter(args []string, marker string) string {
	for i, arg := range args {
		if arg == marker && i+1 < len(args) {
			return segmentFamily(head(args[i+1:]))
		}
	}
	return ""
}

func scriptFamily(script string) string {
	switch {
	case script == "test" || strings.HasPrefix(script, "test:"):
		return "js-test"
	case script == "build" || strings.HasPrefix(script, "build:"):
		return "js-build"
	case script == "lint" || strings.HasPrefix(script, "lint:"):
		return "js-lint"
	case script == "typecheck" || strings.HasPrefix(script, "typecheck:"):
		return "tsc"
	}
	return ""
}

// ---- failure keys and paths ----

var leadingCd = regexp.MustCompile(`^cd\s+(?:"[^"]*"|'[^']*'|\S+)\s*(?:&&|;)\s*`)

func collapse(text string) string { return strings.Join(strings.Fields(text), " ") }

func normalizeCommand(command string) string {
	command = collapse(command)
	for {
		next := leadingCd.ReplaceAllString(command, "")
		if next == command {
			return command
		}
		command = next
	}
}

// recoveryKey identifies a command for exact-match recovery. An unparseable
// (empty) shell command has no key, so two of them never resolve each other.
func recoveryKey(tool *model.ToolOperation) string {
	if isShellName(tool.Name) {
		normalized := normalizeCommand(commandOf(tool))
		if normalized == "" {
			return ""
		}
		return "sh\x00" + normalized
	}
	input := collapse(tool.Input)
	if input == "" {
		return ""
	}
	return tool.Name + "\x00" + input
}

// verifyScope describes how much a verify command covers: Narrowed commands
// (test filters) or explicit Targets limit it; with neither it is repo-wide.
type verifyScope struct {
	Targets  []string
	Narrowed bool
}

func (s verifyScope) repoWide() bool { return !s.Narrowed && len(s.Targets) == 0 }

// successIndex finds the earliest later success that recovers a failure
// without scanning every later success for every failure.
type successIndex struct {
	byKey    map[string][]int
	repoWide map[string][]int
	byTarget map[string][]int
}

func (idx successIndex) add(i int, key, family string, scope verifyScope) {
	if key != "" {
		idx.byKey[key] = append(idx.byKey[key], i)
	}
	if family == "" {
		return
	}
	if scope.repoWide() {
		idx.repoWide[family] = append(idx.repoWide[family], i)
		return
	}
	seen := map[string]struct{}{}
	for _, target := range scope.Targets {
		if target == "" {
			continue
		}
		if _, ok := seen[target]; ok {
			continue
		}
		seen[target] = struct{}{}
		idx.byTarget[family+"\x00"+target] = append(idx.byTarget[family+"\x00"+target], i)
	}
}

func (idx successIndex) firstAfter(i int, key, family string, scope verifyScope) int {
	best := -1
	consider := func(list []int) {
		k := sort.SearchInts(list, i+1)
		if k < len(list) && (best < 0 || list[k] < best) {
			best = list[k]
		}
	}
	if key != "" {
		consider(idx.byKey[key])
	}
	if family == "" {
		return best
	}
	consider(idx.repoWide[family])
	seen := map[string]struct{}{}
	for _, target := range scope.Targets {
		for t := target; t != ""; {
			if _, ok := seen[t]; !ok {
				seen[t] = struct{}{}
				consider(idx.byTarget[family+"\x00"+t])
			}
			slash := strings.LastIndex(t, "/")
			if slash <= 0 {
				break
			}
			t = t[:slash]
		}
	}
	return best
}

// recoveryMatches reports whether a succeeded event (candidate) resolves an
// earlier failed one.
func recoveryMatches(failKey, failFamily string, failScope verifyScope, okKey, okFamily string, okScope verifyScope) bool {
	if failKey != "" && failKey == okKey {
		return true
	}
	if failFamily == "" || failFamily != okFamily {
		return false
	}
	if okScope.repoWide() {
		return true
	}
	for _, fail := range failScope.Targets {
		for _, ok := range okScope.Targets {
			if fail == ok || strings.HasPrefix(fail, ok+"/") {
				return true
			}
		}
	}
	return false
}

var (
	// Flags whose next token is a value, not a target.
	verifyValueFlags = setOf("-count", "-timeout", "-tags", "-parallel", "-cpu", "-coverprofile", "-covermode", "-o",
		"-ldflags", "-bench", "-benchtime", "-race-timeout", "--timeout", "--reporter", "--config", "-c", "--maxfail",
		"--color", "--format", "--cache-dir", "--jobs", "-j", "--target-dir", "--features", "--manifest-path")
	// Flags that narrow what runs; their value is a filter, not a target.
	verifyNarrowFlags = setOf("-run", "-skip", "-k", "-m", "-t", "--filter", "--grep", "--testNamePattern", "--testPathPattern",
		"-p", "--package", "--project", "--lib", "--bin", "--test", "--exclude")
	verifySubcommands = setOf("test", "build", "vet", "run", "run-script", "check", "clippy", "lint", "ci", "typecheck", "watch")
)

// verifyScopeOf extracts the target packages/paths of the first verify segment.
func verifyScopeOf(command string) verifyScope {
	for _, seg := range splitCommand(command) {
		tokens := head(seg.tokens)
		if len(tokens) == 0 || segmentFamily(tokens) == "" {
			continue
		}
		return scopeOfTokens(tokens)
	}
	return verifyScope{}
}

func scopeOfTokens(tokens []string) verifyScope {
	name := baseName(tokens[0])
	args := tokens[1:]
	if (name == "python" || name == "python3") && len(args) >= 2 && args[0] == "-m" {
		name, args = args[1], args[2:]
	}
	jsManager := name == "npm" || name == "pnpm" || name == "yarn" || name == "bun"
	if jsManager && len(args) > 0 && (args[0] == "exec" || args[0] == "dlx") {
		return scopeOfTokens(head(args[1:]))
	}
	var scope verifyScope
	seen := map[string]bool{}
	positional := 0
	runScript := false
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			continue
		}
		if strings.HasPrefix(arg, "-") {
			flag, _, hasValue := strings.Cut(arg, "=")
			switch {
			case verifyNarrowFlags[flag]:
				scope.Narrowed = true
				if !hasValue {
					i++
				}
			case verifyValueFlags[flag]:
				if !hasValue {
					i++
				}
			}
			continue
		}
		positional++
		switch {
		case jsManager && positional == 1:
			runScript = arg == "run" || arg == "run-script"
			continue
		case jsManager && positional == 2 && runScript:
			continue
		case name == "make":
			continue
		case !jsManager && positional == 1 && verifySubcommands[arg]:
			continue
		}
		if target := normalizeTarget(arg); target != "" && !seen[target] {
			seen[target] = true
			scope.Targets = append(scope.Targets, target)
		}
	}
	return scope
}

// normalizeTarget cleans a package/path argument. Repo-wide spellings
// (".", "./...", "...") normalize to "" because they name no narrower target.
func normalizeTarget(arg string) string {
	target := strings.ReplaceAll(arg, "\\", "/")
	target = strings.TrimSuffix(target, "...")
	for strings.HasPrefix(target, "./") {
		target = target[2:]
	}
	target = strings.Trim(target, "/")
	if target == "." {
		return ""
	}
	return target
}

// displayCommand is the failed command with its shell wrapper removed.
func displayCommand(tool *model.ToolOperation) string {
	if isShellName(tool.Name) {
		return normalizeCommand(commandOf(tool))
	}
	return collapse(tool.Input)
}

var structuredPathKeys = map[string]bool{
	"path": true, "file_path": true, "filepath": true, "filename": true,
	"target": true, "target_file": true, "file": true,
}

// touchesOf returns the deduplicated path touches of one tool event. Parsed
// touches win; structured JSON path keys are used only when none were parsed.
func touchesOf(tool *model.ToolOperation) []model.PathTouch {
	var out []model.PathTouch
	seen := map[model.PathTouch]struct{}{}
	add := func(touch model.PathTouch) {
		if touch.Path == "" {
			return
		}
		if _, ok := seen[touch]; ok {
			return
		}
		seen[touch] = struct{}{}
		out = append(out, touch)
	}
	for _, touch := range tool.Paths {
		add(touch)
	}
	if len(out) > 0 || isShellName(tool.Name) {
		return out
	}
	input := strings.TrimSpace(tool.Input)
	if !strings.HasPrefix(input, "{") {
		return nil
	}
	var obj map[string]any
	if json.Unmarshal([]byte(input), &obj) != nil {
		return nil
	}
	direction := structuredDirection(tool)
	keys := make([]string, 0, len(obj))
	for key := range obj {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		if text, ok := obj[key].(string); ok && structuredPathKeys[strings.ToLower(key)] {
			add(model.PathTouch{Path: text, Direction: direction})
		}
	}
	return out
}

func structuredDirection(tool *model.ToolOperation) model.PathDirection {
	name := normalizeName(tool.Name)
	if strings.Contains(name, "delete") || strings.Contains(name, "remove") {
		return model.PathDelete
	}
	switch ClassifyTool(tool) {
	case CategoryExplore:
		return model.PathRead
	case CategoryMutate:
		return model.PathWrite
	}
	return model.PathUnknown
}
