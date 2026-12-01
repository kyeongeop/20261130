package logmask

import (
	"encoding/json"
	"os"
)

// Default limits used when a Config field is left zero.
const (
	DefaultChunkSize   = 64 * 1024
	DefaultMaxLine     = 1024 * 1024
	DefaultMaxTotal    = 10 * 1024 * 1024 * 1024
	DefaultWriteBuffer = 64 * 1024
)

// Config controls a streaming desensitization run. Zero fields fall back to
// the package defaults. MaxTotalBytes is the total throughput budget: once the
// file has yielded that many bytes, the remaining content is skipped.
type Config struct {
	ChunkSize       int   `json:"chunk_size"`
	MaxLineBytes    int   `json:"max_line_bytes"`
	MaxTotalBytes   int64 `json:"max_total_bytes"`
	WriteBufferSize int   `json:"write_buffer_size"`

	MaskJSON bool `json:"mask_json"`
	MaskText bool `json:"mask_text"`

	// SensitiveKeys overrides the built-in JSON key set when non-empty.
	SensitiveKeys []string `json:"sensitive_keys"`

	ReportPath string `json:"report_path"`
}

// SkipRecord locates one skipped region inside the source file.
type SkipRecord struct {
	Reason string `json:"reason"`
	Offset int64  `json:"offset"`
	Length int64  `json:"length"`
}

// Report summarizes one run, including every skipped line or remainder.
type Report struct {
	InputPath      string       `json:"input_path"`
	OutputPath     string       `json:"output_path"`
	BytesRead      int64        `json:"bytes_read"`
	BytesWritten   int64        `json:"bytes_written"`
	LinesProcessed int64        `json:"lines_processed"`
	LinesSkipped   int64        `json:"lines_skipped"`
	Limited        bool         `json:"limited"`
	Skipped        []SkipRecord `json:"skipped"`
}

func (c *Config) withDefaults() Config {
	cfg := *c
	if cfg.ChunkSize <= 0 {
		cfg.ChunkSize = DefaultChunkSize
	}
	if cfg.MaxLineBytes <= 0 {
		cfg.MaxLineBytes = DefaultMaxLine
	}
	if cfg.MaxTotalBytes <= 0 {
		cfg.MaxTotalBytes = DefaultMaxTotal
	}
	if cfg.WriteBufferSize <= 0 {
		cfg.WriteBufferSize = DefaultWriteBuffer
	}
	return cfg
}

// LoadConfig reads a JSON configuration file and fills defaults.
func LoadConfig(path string) (Config, error) {
	var cfg Config
	raw, err := os.ReadFile(path)
	if err != nil {
		return cfg, err
	}
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return cfg, err
	}
	return cfg.withDefaults(), nil
}

// ProcessFile desensitizes inputPath into outputPath with bounded memory and
// bounded total throughput. Output is written to a temp file and atomically
// renamed only on full success; on error the temp file is removed and any
// pre-existing outputPath stays untouched. When reportPath is non-empty and
// processing finishes, a JSON report is written atomically as well.
func ProcessFile(inputPath, outputPath string, cfg Config) (Report, error) {
	cfg = cfg.withDefaults()
	report := Report{InputPath: inputPath, OutputPath: outputPath, Skipped: []SkipRecord{}}

	in, err := os.Open(inputPath)
	if err != nil {
		return report, err
	}
	defer in.Close()

	info, err := in.Stat()
	if err != nil {
		return report, err
	}
	fileSize := info.Size()

	writer, err := newAtomicWriter(outputPath, cfg.WriteBufferSize)
	if err != nil {
		return report, err
	}
	defer writer.Close()

	masker := buildMasker(cfg)
	reader := newChunkReader(in, cfg.ChunkSize, cfg.MaxLineBytes)

	var throughputLimited bool
	for {
		line, offset, tooLong, nextErr := reader.nextLine()
		if isEOF(nextErr) {
			break
		}
		if nextErr != nil {
			return report, nextErr
		}

		if tooLong {
			end := reader.pos
			length := end - offset
			report.Skipped = append(report.Skipped, SkipRecord{
				Reason: ReasonLineTooLong,
				Offset: offset,
				Length: length,
			})
			report.LinesSkipped++
			report.BytesRead = end
		} else {
			masked := masker.Mask(line)
			if _, err := writer.Write(masked); err != nil {
				return report, err
			}
			if err := writer.WriteByte('\n'); err != nil {
				return report, err
			}
			report.BytesWritten += int64(len(masked)) + 1
			report.LinesProcessed++
			report.BytesRead = reader.pos
		}

		if report.BytesRead >= cfg.MaxTotalBytes {
			throughputLimited = true
			remaining := fileSize - report.BytesRead
			if remaining > 0 {
				report.Skipped = append(report.Skipped, SkipRecord{
					Reason: ReasonThroughput,
					Offset: report.BytesRead,
					Length: remaining,
				})
			}
			break
		}
	}

	report.Limited = throughputLimited
	if err := writer.Commit(); err != nil {
		return report, err
	}

	if cfg.ReportPath != "" {
		if err := writeJSONAtomic(cfg.ReportPath, report, cfg.WriteBufferSize); err != nil {
			return report, err
		}
	}
	return report, nil
}

func buildMasker(cfg Config) *Masker {
	if len(cfg.SensitiveKeys) > 0 {
		return NewMaskerWithKeys(cfg.SensitiveKeys, cfg.MaskJSON, cfg.MaskText)
	}
	return NewMasker(cfg.MaskJSON, cfg.MaskText)
}

func writeJSONAtomic(path string, value interface{}, bufferSize int) error {
	payload, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	payload = append(payload, '\n')
	writer, err := newAtomicWriter(path, bufferSize)
	if err != nil {
		return err
	}
	if _, err := writer.Write(payload); err != nil {
		writer.Close()
		return err
	}
	return writer.Commit()
}
