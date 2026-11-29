package model

import "testing"

func TestPathResolverUsesTurnContextAndRetainsRawPath(t *testing.T) {
	r := NewPathResolver(Session{Agent: "codex", Path: "/logs/s", CWD: "/work/root", Turns: []Turn{{ID: "a", CWD: "/work/a"}, {ID: "b", CWD: "/work/b"}}})
	a := r.Resolve(Event{TurnID: "a"}, PathTouch{Path: "src/../main.go"})
	b := r.Resolve(Event{TurnID: "b"}, PathTouch{Path: "main.go"})
	abs := r.Resolve(Event{}, PathTouch{Path: "/work/a/main.go"})
	if a.RawPath != "src/../main.go" || a.ResolvedPath != "/work/a/main.go" || a.Key != abs.Key || a.Key == b.Key {
		t.Fatalf("wrong resource identity: a=%+v b=%+v abs=%+v", a, b, abs)
	}
}

func TestUnresolvedPathsStaySourceScoped(t *testing.T) {
	a := NewPathResolver(Session{Path: "/logs/a"}).Resolve(Event{}, PathTouch{Path: "src/main.go"})
	b := NewPathResolver(Session{Path: "/logs/b"}).Resolve(Event{}, PathTouch{Path: "src/main.go"})
	if a.ResolvedPath != "" || a.Key == b.Key {
		t.Fatalf("unresolved paths merged: %+v %+v", a, b)
	}
	home := NewPathResolver(Session{CWD: "/work"}).Resolve(Event{}, PathTouch{Path: "~/main.go"})
	if home.ResolvedPath != "" {
		t.Fatalf("historical home path resolved using current environment: %+v", home)
	}
}

func TestProjectionDoesNotInterpretProviderRecordNames(t *testing.T) {
	e := Event{Type: ToolEvent, Source: SourceReference{Record: "response_item/function_call"}}
	if e.Projection() != "" {
		t.Fatal("domain inferred provider-specific semantics")
	}
	e.ProjectionKind = ProjectionRuntime
	if e.Projection() != "runtime" {
		t.Fatal("explicit normalized semantics were ignored")
	}
}

func TestCapturedUnknownContextDoesNotUseFutureTurnDirectory(t *testing.T) {
	r := NewPathResolver(Session{CWD: "/work", Turns: []Turn{{ID: "t", CWD: "/future"}}})
	unknown := r.Resolve(Event{TurnID: "t", Context: &EventContext{}}, PathTouch{Path: "main.go"})
	known := r.Resolve(Event{TurnID: "t", Context: &EventContext{CWD: "/earlier"}}, PathTouch{Path: "main.go"})
	if unknown.ResolvedPath != "" || known.ResolvedPath != "/earlier/main.go" {
		t.Fatalf("context snapshot was replaced by final turn state: %+v %+v", unknown, known)
	}
}
