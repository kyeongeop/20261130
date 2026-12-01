package audit

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const headSuffix = ".head"

// Log is an append-only JSON-lines audit file. Its public API deliberately has
// no Update, Delete, Truncate, or Rewrite methods.
type Log struct {
	mu       sync.Mutex
	path     string
	headPath string
	file     *os.File
	lastHash string
	lastSeq  uint64
}

type head struct {
	Sequence uint64 `json:"sequence"`
	Hash     string `json:"hash"`
}

// Open opens or creates an audit log. Existing records are verified before the
// log becomes writable.
func Open(path string) (*Log, error) {
	if strings.TrimSpace(path) == "" {
		return nil, errors.New("audit: empty log path")
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("audit: resolve path: %w", err)
	}
	if err := ensurePrivateDir(filepath.Dir(abs)); err != nil {
		return nil, err
	}
	if info, err := os.Lstat(abs); err == nil && info.Mode()&os.ModeSymlink != 0 {
		return nil, errors.New("audit: refusing symlink audit file")
	} else if err != nil && !os.IsNotExist(err) {
		return nil, fmt.Errorf("audit: inspect log: %w", err)
	}

	last, err := readLast(abs)
	if err != nil {
		return nil, err
	}
	headPath := abs + headSuffix
	expected, hasHead, err := readHead(headPath)
	if err != nil {
		return nil, err
	}
	if hasHead {
		if last == nil || last.Sequence != expected.Sequence || !equalDigest(last.Hash, expected.Hash) {
			return nil, fmt.Errorf("%w: log is shorter than its head anchor", ErrIntegrity)
		}
	} else if last != nil {
		if err := writeHead(headPath, head{Sequence: last.Sequence, Hash: last.Hash}); err != nil {
			return nil, err
		}
	}
	file, err := os.OpenFile(abs, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o600)
	if err != nil {
		return nil, fmt.Errorf("audit: open append-only log: %w", err)
	}
	if err := file.Chmod(0o600); err != nil {
		_ = file.Close()
		return nil, fmt.Errorf("audit: secure log permissions: %w", err)
	}
	log := &Log{path: abs, headPath: headPath, file: file}
	if last != nil {
		log.lastHash, log.lastSeq = last.Hash, last.Sequence
	}
	return log, nil
}

func ensurePrivateDir(dir string) error {
	_, statErr := os.Stat(dir)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("audit: create directory: %w", err)
	}
	if !os.IsNotExist(statErr) {
		return nil
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		return fmt.Errorf("audit: secure directory permissions: %w", err)
	}
	return nil
}

// Close closes the underlying file descriptor. The audit records remain on
// disk unchanged.
func (l *Log) Close() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.file == nil {
		return nil
	}
	err := l.file.Close()
	l.file = nil
	return err
}

// Append writes exactly one record after validating the actor, reason, and
// request identifier. The file is opened with O_APPEND and each record is
// fsynced before this method returns.
func (l *Log) Append(ctx Request, entry Entry) (Entry, error) {
	if err := ValidateRequest(ctx); err != nil {
		return Entry{}, err
	}
	if strings.TrimSpace(entry.Action) == "" || strings.TrimSpace(entry.Resource) == "" {
		return Entry{}, ErrInvalidEntry
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.file == nil {
		return Entry{}, errors.New("audit: log is closed")
	}

	entry.Sequence = l.lastSeq + 1
	entry.Timestamp = time.Now().UTC()
	entry.Subject = strings.TrimSpace(ctx.Subject)
	entry.Reason = strings.TrimSpace(ctx.Reason)
	entry.RequestID = strings.TrimSpace(ctx.RequestID)
	entry.PreviousHash = l.lastHash
	entry.Hash = ""
	hash, err := entryHash(entry)
	if err != nil {
		return Entry{}, err
	}
	entry.Hash = hash

	line, err := json.Marshal(entry)
	if err != nil {
		return Entry{}, fmt.Errorf("audit: encode entry: %w", err)
	}
	line = append(line, '\n')
	if _, err := l.file.Write(line); err != nil {
		return Entry{}, fmt.Errorf("audit: append entry: %w", err)
	}
	if err := l.file.Sync(); err != nil {
		return Entry{}, fmt.Errorf("audit: sync entry: %w", err)
	}
	if err := writeHead(l.headPath, head{Sequence: entry.Sequence, Hash: entry.Hash}); err != nil {
		return Entry{}, err
	}
	l.lastHash, l.lastSeq = entry.Hash, entry.Sequence
	return entry, nil
}

// ValidateRequest checks the fields required by every audited operation.
func ValidateRequest(req Request) error {
	if strings.TrimSpace(req.Subject) == "" ||
		strings.TrimSpace(req.Reason) == "" ||
		strings.TrimSpace(req.RequestID) == "" {
		return ErrInvalidEntry
	}
	return nil
}

// Entries verifies the complete chain and returns a detached copy.
func (l *Log) Entries() ([]Entry, error) {
	l.mu.Lock()
	path := l.path
	l.mu.Unlock()
	return ReadAll(path)
}

// ReadAll verifies and returns all entries from an audit log without modifying
// it. It is the only read path exposed by this package.
func ReadAll(path string) ([]Entry, error) {
	file, err := os.Open(path)
	if os.IsNotExist(err) {
		if _, hasHead, headErr := readHead(path + headSuffix); headErr != nil {
			return nil, headErr
		} else if hasHead {
			return nil, fmt.Errorf("%w: audit file is missing", ErrIntegrity)
		}
		return []Entry{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("audit: open log: %w", err)
	}
	defer file.Close()
	entries, err := decode(file)
	if err != nil {
		return nil, err
	}
	expected, hasHead, err := readHead(path + headSuffix)
	if err != nil {
		return nil, err
	}
	if hasHead {
		if len(entries) == 0 {
			return nil, fmt.Errorf("%w: audit file is empty but head anchor exists", ErrIntegrity)
		}
		last := entries[len(entries)-1]
		if last.Sequence != expected.Sequence || !equalDigest(last.Hash, expected.Hash) {
			return nil, fmt.Errorf("%w: audit file does not match its head anchor", ErrIntegrity)
		}
	}
	return entries, nil
}

func readLast(path string) (*Entry, error) {
	file, err := os.Open(path)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("audit: open existing log: %w", err)
	}
	defer file.Close()
	entries, err := decode(file)
	if err != nil {
		return nil, err
	}
	if len(entries) == 0 {
		return nil, nil
	}
	return &entries[len(entries)-1], nil
}

func decode(r io.Reader) ([]Entry, error) {
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 0, 64<<10), 4<<20)
	var entries []Entry
	var previous string
	var sequence uint64
	for scanner.Scan() {
		line := bytes.TrimSpace(scanner.Bytes())
		if len(line) == 0 {
			return nil, fmt.Errorf("%w: blank line at record %d", ErrIntegrity, len(entries)+1)
		}
		var entry Entry
		if err := json.Unmarshal(line, &entry); err != nil {
			return nil, fmt.Errorf("%w: record %d: %v", ErrIntegrity, len(entries)+1, err)
		}
		if entry.Sequence != sequence+1 || entry.PreviousHash != previous {
			return nil, fmt.Errorf("%w: broken chain at record %d", ErrIntegrity, entry.Sequence)
		}
		want, err := entryHash(entry)
		if err != nil || !equalDigest(want, entry.Hash) {
			return nil, fmt.Errorf("%w: record %d hash mismatch", ErrIntegrity, entry.Sequence)
		}
		entries = append(entries, entry)
		previous, sequence = entry.Hash, entry.Sequence
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("audit: read log: %w", err)
	}
	return entries, nil
}

func entryHash(entry Entry) (string, error) {
	entry.Hash = ""
	data, err := json.Marshal(entry)
	if err != nil {
		return "", fmt.Errorf("audit: hash entry: %w", err)
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:]), nil
}

func equalDigest(a, b string) bool {
	if len(a) != len(b) {
		return false
	}
	var diff byte
	for i := range a {
		diff |= a[i] ^ b[i]
	}
	return diff == 0
}

func readHead(path string) (head, bool, error) {
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return head{}, false, nil
	}
	if err != nil {
		return head{}, false, fmt.Errorf("audit: read head anchor: %w", err)
	}
	var h head
	if err := json.Unmarshal(data, &h); err != nil {
		return head{}, false, fmt.Errorf("%w: invalid head anchor", ErrIntegrity)
	}
	if h.Sequence == 0 || len(h.Hash) != sha256.Size*2 {
		return head{}, false, fmt.Errorf("%w: invalid head anchor", ErrIntegrity)
	}
	return h, true, nil
}

func writeHead(path string, h head) error {
	data, err := json.Marshal(h)
	if err != nil {
		return fmt.Errorf("audit: encode head anchor: %w", err)
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".audit-head-*")
	if err != nil {
		return fmt.Errorf("audit: create head anchor: %w", err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("audit: secure head anchor: %w", err)
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("audit: write head anchor: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("audit: sync head anchor: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("audit: close head anchor: %w", err)
	}
	if err := os.Rename(tmpName, path); err != nil {
		return fmt.Errorf("audit: install head anchor: %w", err)
	}
	return nil
}
