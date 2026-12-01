package main

import (
	"bufio"
	"os"
)

// quoteJSONString renders a Go string as a JSON string literal.
func quoteJSONString(value string) string {
	output := []byte{'"'}
	for index := 0; index < len(value); index++ {
		char := value[index]
		switch char {
		case '"':
			output = append(output, '\\', '"')
		case '\\':
			output = append(output, '\\', '\\')
		case '\n':
			output = append(output, '\\', 'n')
		case '\r':
			output = append(output, '\\', 'r')
		case '\t':
			output = append(output, '\\', 't')
		case '\b':
			output = append(output, '\\', 'b')
		case '\f':
			output = append(output, '\\', 'f')
		default:
			if char < 0x20 {
				output = append(output,
					'\\', 'u', '0', '0',
					hexDigit(char>>4), hexDigit(char&0x0f))
				continue
			}
			output = append(output, char)
		}
	}
	output = append(output, '"')
	return string(output)
}

func hexDigit(value byte) byte {
	if value < 10 {
		return '0' + value
	}
	return 'a' + value - 10
}

// Process redacts newline-delimited log records from input to output.
// Blank lines and lines that are not valid JSON are passed through
// unchanged so mixed application logs remain readable.
func Process(input *os.File, output *os.File) error {
	scanner := bufio.NewScanner(input)
	scanner.Buffer(make([]byte, 0, 64*1024), 16*1024*1024)
	writer := bufio.NewWriter(output)
	for scanner.Scan() {
		line := scanner.Text()
		masked, ok := MaskRecord(line)
		if !ok {
			masked = line
		}
		if _, err := writer.WriteString(masked); err != nil {
			return err
		}
		if err := writer.WriteByte('\n'); err != nil {
			return err
		}
	}
	if err := scanner.Err(); err != nil {
		return err
	}
	return writer.Flush()
}

func main() {
	if err := Process(os.Stdin, os.Stdout); err != nil {
		os.Stderr.WriteString("logmask: " + err.Error() + "\n")
		os.Exit(1)
	}
}
