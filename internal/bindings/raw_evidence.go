package bindings

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"io"
	"os"

	"github.com/amlun/agentlens/internal/model"
)

var errSourceChanged = errors.New("会话日志已变化，请重新打开会话后重试")

// Only referenced records are read. Each position is bound to a digest, and
// long records are hashed as a stream while only a bounded preview is retained.
func readEventRaw(path string, event model.Event) (map[uint64]string, error) {
	refs := map[uint64]model.SourceReference{}
	add := func(ref model.SourceReference) {
		if ref.Line == 0 {
			return
		}
		old, ok := refs[ref.Line]
		if !ok || old.Length == 0 {
			refs[ref.Line] = ref
		}
	}
	add(event.Source)
	if event.Tool != nil {
		ref := event.Tool.ResultSource
		if ref.Line == 0 {
			ref.Line = event.Tool.ResultLine
		}
		add(ref)
		forEachOutcomeEvidence(event.Tool.Outcome, func(e model.OutcomeEvidence) {
			add(model.SourceReference{Line: e.Line, Offset: e.Offset, Length: e.Length, Digest: e.Digest})
		})
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	out := make(map[uint64]string, len(refs))
	fallback := map[uint64]struct{}{}
	buffer := make([]byte, 32*1024)
	for line, ref := range refs {
		if ref.Length <= 0 || ref.Digest == ([16]byte{}) {
			fallback[line] = struct{}{}
			continue
		}
		if ref.Offset < 0 || ref.Offset > info.Size() || ref.Length > info.Size()-ref.Offset {
			return nil, errSourceChanged
		}
		reader := io.NewSectionReader(f, ref.Offset, ref.Length)
		preview, err := io.ReadAll(io.LimitReader(reader, int64(4*maxRawLineRunes+4)))
		if err != nil {
			return nil, err
		}
		hash := sha256.New()
		hash.Write(preview)
		if _, err := io.CopyBuffer(hash, reader, buffer); err != nil {
			return nil, err
		}
		if !bytes.Equal(hash.Sum(nil)[:16], ref.Digest[:]) {
			return nil, errSourceChanged
		}
		out[line] = string(preview)
	}
	if len(fallback) > 0 {
		legacy, err := readLinesByNumber(path, fallback)
		if err != nil {
			return nil, err
		}
		for line, raw := range legacy {
			out[line] = raw
		}
	}
	return out, nil
}

func forEachOutcomeEvidence(outcome *model.ToolOutcome, visit func(model.OutcomeEvidence)) {
	if outcome == nil {
		return
	}
	for _, ref := range outcome.EvidenceRefs {
		visit(ref)
	}
	forEachOutcomeEvidence(outcome.Execution, visit)
}
