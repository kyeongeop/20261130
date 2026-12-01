// Package scanner walks a directory tree and finds stale key references in
// local config files, environment files and task definitions.
package scanner

import (
	"bufio"
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"rotctl/internal/checklist"
	"rotctl/internal/refs"
)

const maxFileSize = 4 << 20 // 4 MiB; larger files are almost never config.

var skipDirs = map[string]bool{
	".git": true, ".hg": true, ".svn": true,
	"node_modules": true, "vendor": true,
}

// Kind classifies a file as config, env or task definition; "" means the
// file is out of scope for the scan.
func Kind(path string) string {
	base := filepath.Base(path)
	lower := strings.ToLower(base)
	ext := strings.ToLower(filepath.Ext(lower))

	if base == ".env" || strings.HasPrefix(lower, ".env.") || strings.HasSuffix(lower, ".env") {
		return "env"
	}
	switch ext {
	case ".service", ".timer", ".socket", ".cron", ".job":
		return "task"
	}
	if base == "crontab" || strings.HasPrefix(lower, "taskfile.") ||
		strings.Contains(filepath.ToSlash(path), "/cron.d/") ||
		strings.Contains(filepath.ToSlash(path), "/cron.daily/") {
		return "task"
	}
	switch ext {
	case ".json", ".yaml", ".yml", ".toml", ".ini", ".conf", ".cfg", ".properties":
		return "config"
	}
	return ""
}

// Scan walks root and builds a checklist of stale references to any pattern
// in the reference set. newKey is the replacement written into the manifest.
func Scan(root string, set *refs.Set, newKey string) (*checklist.Checklist, error) {
	cl := &checklist.Checklist{
		Version:     1,
		GeneratedAt: time.Now().UTC(),
		Root:        root,
		OldKeys:     set.Patterns(),
		NewKey:      newKey,
	}
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if skipDirs[d.Name()] {
				return filepath.SkipDir
			}
			return nil
		}
		kind := Kind(path)
		if kind == "" {
			return nil
		}
		info, err := d.Info()
		if err != nil || info.Size() > maxFileSize {
			return nil
		}
		items, err := scanFile(path, kind, set, newKey)
		if err != nil {
			return nil // unreadable or binary: skip, never abort the scan
		}
		cl.Items = append(cl.Items, items...)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return cl, nil
}

func scanFile(path, kind string, set *refs.Set, newKey string) ([]checklist.Item, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if bytes.IndexByte(data, 0) >= 0 {
		return nil, errBinary
	}
	var items []checklist.Item
	sc := bufio.NewScanner(bytes.NewReader(data))
	sc.Buffer(make([]byte, 0, 64<<10), 1<<20)
	lineNo := 0
	for sc.Scan() {
		lineNo++
		matched := set.Match(sc.Text())
		if matched == "" {
			continue
		}
		items = append(items, checklist.Item{
			ID:          checklist.ItemID(path, lineNo, matched),
			File:        path,
			Line:        lineNo,
			Kind:        kind,
			Matched:     matched,
			Action:      "replace",
			ReplaceWith: newKey,
			Status:      checklist.StatusPending,
		})
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	return items, nil
}

var errBinary = fs.ErrInvalid
