package bufiojson

import (
	"bufio"
	"io"
)

func ScanLines(reader io.Reader, visit func(string) error) error {
	scanner := bufio.NewScanner(reader)
	scanner.Buffer(make([]byte, 0, 64*1024), 8*1024*1024)
	for scanner.Scan() {
		line := scanner.Text()
		if line == "" {
			continue
		}
		if err := visit(line); err != nil {
			return err
		}
	}
	return scanner.Err()
}

func WriteLines(writer io.Writer, lines []string) error {
	buffered := bufio.NewWriter(writer)
	for _, line := range lines {
		if _, err := buffered.WriteString(line); err != nil {
			return err
		}
		if err := buffered.WriteByte('\n'); err != nil {
			return err
		}
	}
	return buffered.Flush()
}
