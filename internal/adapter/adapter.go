package adapter

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"os"
	"time"

	"github.com/amlun/agentlens/internal/model"
)

type record map[string]json.RawMessage

func ParseFile(path string) (model.Session, error) {
	f, err := os.Open(path)
	if err != nil {
		return model.Session{}, err
	}
	defer f.Close()
	return Parse(f, path)
}

func Parse(r io.Reader, path string) (model.Session, error) {
	br := bufio.NewReaderSize(r, 64*1024)
	line, readErr := readRecord(br)
	p, err := ParserFor(path, line)
	if err != nil {
		return model.Session{}, err
	}
	lineNo := uint64(0)
	var offset int64
	for {
		if len(line) > 0 {
			lineNo++
			if _, feedErr := FeedAt(p, line, lineNo, offset, offset+int64(len(line))); feedErr != nil {
				partial, _ := p.Session()
				return partial, feedErr
			}
		}
		offset += int64(len(line))
		if readErr != nil {
			if readErr == io.EOF {
				break
			}
			return model.Session{}, readErr
		}
		line, readErr = readRecord(br)
	}
	return p.Session()
}

// Borrow the reader buffer for ordinary records. Only long JSONL records need
// an owned accumulation buffer; Feed completes before the next reader call.
func readRecord(reader *bufio.Reader) ([]byte, error) {
	part, err := reader.ReadSlice('\n')
	if err != bufio.ErrBufferFull {
		return part, err
	}
	owned := append([]byte(nil), part...)
	for err == bufio.ErrBufferFull {
		part, err = reader.ReadSlice('\n')
		owned = append(owned, part...)
	}
	return owned, err
}

func object(raw json.RawMessage) record {
	var out record
	_ = json.Unmarshal(raw, &out)
	return out
}
func str(raw json.RawMessage) string { var s string; _ = json.Unmarshal(raw, &s); return s }
func rawString(raw json.RawMessage) string {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return ""
	}
	var s string
	if json.Unmarshal(trimmed, &s) == nil {
		return s
	}
	return string(trimmed)
}
func number(raw json.RawMessage) float64 {
	var n float64
	_ = json.Unmarshal(raw, &n)
	return n
}
func first(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}
func parseTime(v string) time.Time { t, _ := time.Parse(time.RFC3339Nano, v); return t }
