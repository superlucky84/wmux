// Package lines reads the newline-delimited records that agent CLIs append (Codex rollouts, Claude transcripts).
//
// Records grow for the whole life of a conversation and real ones pass tens of megabytes, so a reader never loads a
// file at once: it streams complete lines from an offset, leaves a partial last line for the next read, and steps
// over a line too large to parse instead of stopping there.
package lines

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
)

// MaxLine is the largest line handed to a parser. Longer lines (large tool output, inline images) are skipped.
const MaxLine = 16 << 20

// ErrRewound means the file is now shorter than the stored offset: it was replaced or cut, so the offset no longer
// names a position in the record that was being followed.
var ErrRewound = errors.New("record file is shorter than the stored position")

// Line is one complete line. Skipped is set, and Data is nil, for a line longer than MaxLine.
type Line struct {
	Offset  int64
	Data    []byte
	Skipped bool
}

// Read returns the complete lines after offset and the offset after the last one.
func Read(path string, offset int64) ([]Line, int64, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, offset, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return nil, offset, err
	}
	if info.Size() < offset {
		return nil, offset, fmt.Errorf("%w: %d < %d", ErrRewound, info.Size(), offset)
	}
	if _, err := file.Seek(offset, io.SeekStart); err != nil {
		return nil, offset, err
	}
	reader := bufio.NewReaderSize(file, 256<<10)
	var out []Line
	position := offset
	var buf []byte
	length, skipped := 0, false
	for {
		chunk, err := reader.ReadSlice('\n')
		length += len(chunk)
		if !skipped {
			if length > MaxLine {
				skipped, buf = true, nil
			} else {
				buf = append(buf, chunk...)
			}
		}
		if err == bufio.ErrBufferFull {
			continue
		}
		if err != nil {
			return out, position, nil // EOF: a partial last line waits for the next read
		}
		line := Line{Offset: position, Skipped: skipped}
		if !skipped {
			line.Data = bytes.TrimSpace(buf)
		}
		if skipped || len(line.Data) > 0 {
			out = append(out, line)
		}
		position += int64(length)
		buf, length, skipped = buf[:0:0], 0, false
	}
}

// End returns the offset after the last complete line, reading only the tail of the file.
func End(path string) (int64, error) {
	file, err := os.Open(path)
	if err != nil {
		return 0, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return 0, err
	}
	const step = 64 << 10
	buf := make([]byte, step)
	for end := info.Size(); end > 0; {
		start := max(end-step, 0)
		n, err := file.ReadAt(buf[:end-start], start)
		if err != nil && err != io.EOF {
			return 0, err
		}
		if i := bytes.LastIndexByte(buf[:n], '\n'); i >= 0 {
			return start + int64(i) + 1, nil
		}
		end = start
	}
	return 0, nil
}
