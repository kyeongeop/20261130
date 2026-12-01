package logmask

import (
	"bufio"
	"os"
)

// atomicWriter streams output to a temporary file next to the final path and
// only exposes the result through Commit (fsync + rename). On any failure or
// explicit Close the temp file is removed, so a pre-existing same-named
// result is never replaced by partial output.
type atomicWriter struct {
	finalPath string
	tmpPath   string
	file      *os.File
	buf       *bufio.Writer
	committed bool
	closed    bool
}

func newAtomicWriter(finalPath string, bufferSize int) (*atomicWriter, error) {
	dir, base := splitPath(finalPath)
	if dir == "" {
		dir = "."
	}
	tmpPath := dir + string(os.PathSeparator) + "." + base + ".tmp-" + itoa(int(os.Getpid()))
	file, err := os.OpenFile(tmpPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL|os.O_TRUNC, 0o600)
	if err != nil {
		return nil, err
	}
	return &atomicWriter{
		finalPath: finalPath,
		tmpPath:   tmpPath,
		file:      file,
		buf:       bufio.NewWriterSize(file, bufferSize),
	}, nil
}

func (w *atomicWriter) Write(p []byte) (int, error) { return w.buf.Write(p) }

func (w *atomicWriter) WriteByte(b byte) error { return w.buf.WriteByte(b) }

// Commit flushes, fsyncs and renames the temp file onto the final path.
func (w *atomicWriter) Commit() error {
	if w.committed {
		return nil
	}
	if err := w.buf.Flush(); err != nil {
		w.abort()
		return err
	}
	if err := w.file.Sync(); err != nil {
		w.abort()
		return err
	}
	if err := w.file.Close(); err != nil {
		w.abort()
		return err
	}
	if err := os.Rename(w.tmpPath, w.finalPath); err != nil {
		w.abort()
		return err
	}
	w.committed = true
	w.closed = true
	return nil
}

// Close removes an uncommitted temp file. Committed writers are a no-op.
func (w *atomicWriter) Close() {
	if w.committed || w.closed {
		return
	}
	w.abort()
}

func (w *atomicWriter) abort() {
	if !w.closed {
		_ = w.file.Close()
		w.closed = true
	}
	_ = os.Remove(w.tmpPath)
}

// splitPath breaks a path into its directory and base name without importing
// path/filepath.
func splitPath(path string) (dir, base string) {
	lastSep := -1
	for i := 0; i < len(path); i++ {
		if path[i] == '/' || path[i] == os.PathSeparator {
			lastSep = i
		}
	}
	if lastSep < 0 {
		return "", path
	}
	return path[:lastSep], path[lastSep+1:]
}

// itoa converts a non-negative int to its decimal string without strconv.
func itoa(value int) string {
	if value == 0 {
		return "0"
	}
	var digits [20]byte
	i := len(digits)
	for value > 0 {
		i--
		digits[i] = byte('0' + value%10)
		value /= 10
	}
	return string(digits[i:])
}
