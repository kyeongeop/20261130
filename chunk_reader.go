package logmask

import "os"

// eofError mirrors io.EOF (same Error string) while keeping imports limited.
type eofError struct{}

func (eofError) Error() string { return "EOF" }

var errEOF = eofError{}

func isEOF(err error) bool {
	if err == nil {
		return false
	}
	return err == errEOF || err.Error() == "EOF"
}

// chunkReader splits an *os.File into lines using one fixed-size read buffer.
// A line longer than maxLineBytes is never assembled fully: its leading bytes
// are discarded and the remainder is drained without extra allocations, so
// peak memory stays bounded by chunkSize + maxLineBytes regardless of file
// or line size.
type chunkReader struct {
	file         *os.File
	buf          []byte
	window       []byte // unconsumed view into retained
	retained     []byte // storage of bytes carried across Read calls
	line         []byte // assembled line (without its newline)
	lineLen      int    // logical length of the assembled line
	maxLineBytes int

	pos       int64 // bytes read from the file so far
	lineStart int64 // pos where the current line began
	draining  bool  // skipping an overlong line until its next newline
	eof       bool
	bomDone   bool
}

func newChunkReader(file *os.File, chunkSize, maxLineBytes int) *chunkReader {
	if chunkSize < 16 {
		chunkSize = 16
	}
	if maxLineBytes < 1 {
		maxLineBytes = 1
	}
	return &chunkReader{
		file:         file,
		buf:          make([]byte, chunkSize),
		maxLineBytes: maxLineBytes,
	}
}

// nextLine returns the next line (newline excluded) and its start offset.
// errEOF signals a clean end of file; tooLong reports that the line exceeded
// the limit and only its first maxLineBytes bytes are returned.
func (r *chunkReader) nextLine() (line []byte, offset int64, tooLong bool, err error) {
	r.line = nil
	r.lineLen = 0
	r.draining = false
	r.lineStart = r.pos
	offset = r.lineStart
	overflowed := false

	for {
		if len(r.window) == 0 {
			if err = r.refill(); err != nil {
				if isEOF(err) {
					if r.pos > r.lineStart {
						return r.snapshot(), r.lineStart, overflowed, nil
					}
					return nil, r.lineStart, false, errEOF
				}
				return nil, r.lineStart, false, err
			}
		}

		nl := indexNewline(r.window)
		if nl >= 0 {
			chunk := r.window[:nl]
			if nl > 0 && r.window[nl-1] == '\r' {
				chunk = r.window[:nl-1]
			}
			r.advance(nl + 1)
			r.pos += int64(nl + 1)
			if r.appendWithinLimit(chunk) {
				overflowed = true
			}
			return r.snapshot(), r.lineStart, overflowed, nil
		}

		chunk := r.window
		r.advance(len(chunk))
		r.pos += int64(len(chunk))
		if !r.draining && r.appendWithinLimit(chunk) {
			overflowed = true
			r.line = r.line[:r.maxLineBytes]
		}
		if overflowed {
			r.draining = true
		}
	}
}

// refill reads the next chunk into buf and copies it behind any retained
// tail, so r.window always stays one contiguous owned slice.
func (r *chunkReader) refill() error {
	if r.eof {
		return errEOF
	}
	n, err := r.file.Read(r.buf)

	if n > 0 {
		// Copy into fresh storage: window may still alias the old retained
		// array while this loop iteration is processing its bytes.
		merged := make([]byte, len(r.retained)+n)
		copy(merged, r.retained)
		copy(merged[len(r.retained):], r.buf[:n])
		r.retained = merged
	}
	r.window = r.retained

	if n > 0 && !r.bomDone {
		r.bomDone = true
		window := r.window
		if len(window) >= 3 && window[0] == 0xEF && window[1] == 0xBB && window[2] == 0xBF {
			r.advance(3)
			r.pos += 3
		}
	}

	if n > 0 {
		return nil
	}
	if err == nil || isEOF(err) {
		r.eof = true
		return errEOF
	}
	return err
}

// advance consumes the first n bytes of the window. The remaining tail is
// compacted to the front of retained for the next refill.
func (r *chunkReader) advance(n int) {
	if n >= len(r.window) {
		r.retained = r.retained[:0]
		r.window = nil
		return
	}
	tail := r.window[n:]
	kept := make([]byte, len(tail))
	copy(kept, tail)
	r.retained = kept
	r.window = r.retained
}

// appendWithinLimit appends chunk to the assembled line while honoring
// maxLineBytes.
func (r *chunkReader) appendWithinLimit(chunk []byte) bool {
	room := r.maxLineBytes - r.lineLen
	if room >= len(chunk) {
		r.line = append(r.line, chunk...)
		r.lineLen += len(chunk)
		return false
	}
	if room > 0 {
		r.line = append(r.line, chunk[:room]...)
		r.lineLen += room
	}
	return true
}

func (r *chunkReader) snapshot() []byte {
	out := make([]byte, len(r.line))
	copy(out, r.line)
	return out
}

func indexNewline(b []byte) int {
	for i := 0; i < len(b); i++ {
		if b[i] == '\n' {
			return i
		}
	}
	return -1
}
