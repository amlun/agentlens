package tail

import (
	"bufio"
	"bytes"
	"io"
	"os"
	"time"
)

// Reader keeps only the unfinished record, not the whole appended file.
type Reader struct {
	Path         string
	offset       int64
	pending      []byte
	fileInfo     os.FileInfo
	nextLine     uint64
	resetPending bool
}

type Line struct {
	Number      uint64
	Text        string
	Offset, End int64
}
type Record struct {
	Number      uint64
	Offset, End int64
	Raw         []byte
	Reset       bool
}
type Result struct {
	Lines []Line
	Reset bool
	Count int
}

func New(path string) *Reader { return &Reader{Path: path} }
func (r *Reader) Version() (int64, time.Time, bool) {
	if r == nil || r.fileInfo == nil {
		return 0, time.Time{}, false
	}
	return r.offset, r.fileInfo.ModTime(), true
}
func (r *Reader) Reset() {
	r.offset = 0
	r.pending = nil
	r.fileInfo = nil
	r.nextLine = 0
	r.resetPending = true
}

func (r *Reader) Read() (Result, error) {
	var lines []Line
	result, err := r.ReadEach(func(record Record) error {
		raw := bytes.TrimRight(record.Raw, "\r\n")
		if len(bytes.TrimSpace(raw)) > 0 {
			lines = append(lines, Line{Number: record.Number, Text: string(raw), Offset: record.Offset, End: record.End})
		}
		return nil
	})
	result.Lines = lines
	return result, err
}

// ReadEach borrows Raw only for the duration of consume. The read is bounded by
// the file version observed at open; bytes appended later belong to the next tick.
// Lines larger than the buffer are supported without Scanner's token limit.
func (r *Reader) ReadEach(consume func(Record) error) (Result, error) {
	f, err := os.Open(r.Path)
	if err != nil {
		if os.IsNotExist(err) {
			return Result{}, nil
		}
		return Result{}, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return Result{}, err
	}
	reset := r.resetPending || info.Size() < r.offset || (r.fileInfo != nil && !os.SameFile(r.fileInfo, info)) || (r.fileInfo != nil && info.Size() == r.offset && !info.ModTime().Equal(r.fileInfo.ModTime()))
	if reset {
		r.offset = 0
		r.pending = nil
		r.nextLine = 0
	}
	r.resetPending = false
	r.fileInfo = info
	result := Result{Reset: reset}
	if info.Size() == r.offset {
		return result, nil
	}
	start := r.offset
	reader := bufio.NewReaderSize(io.NewSectionReader(f, start, info.Size()-start), 64*1024)
	recordOffset := start - int64(len(r.pending))
	buffered := r.pending
	r.pending = nil
	first := true
	for {
		part, readErr := reader.ReadSlice('\n')
		r.offset += int64(len(part))
		complete := len(part) > 0 && part[len(part)-1] == '\n'
		var raw []byte
		if len(buffered) > 0 {
			buffered = append(buffered, part...)
			raw = buffered
		} else {
			raw = part
		}
		if complete {
			r.nextLine++
			result.Count++
			if err := consume(Record{Number: r.nextLine, Offset: recordOffset, End: r.offset, Raw: raw, Reset: reset && first}); err != nil {
				r.Reset()
				return result, err
			}
			first = false
			buffered = nil
			recordOffset = r.offset
		} else if len(raw) > 0 {
			if len(buffered) == 0 {
				buffered = append([]byte(nil), raw...)
			}
		}
		if readErr == bufio.ErrBufferFull {
			continue
		}
		if readErr != nil {
			r.pending = buffered
			if readErr == io.EOF {
				return result, nil
			}
			return result, readErr
		}
	}
}
func (r *Reader) Flush() string {
	line := string(bytes.TrimSpace(r.pending))
	r.pending = nil
	return line
}
