package logmask

// maskTextPatterns rewrites plain-text sensitive patterns in a line:
//   - emails: local@domain -> ******
//   - mobile numbers: an 11-digit run starting with 1 keeps head 3 / tail 4
//   - long digit runs (15-19 digits, ID/bank card style) keep head 4 / tail 4
//
// Shorter digit runs are left untouched. The scan is single-pass so memory
// stays proportional to the output line only.
func maskTextPatterns(line []byte) []byte {
	out := make([]byte, 0, len(line))
	for i := 0; i < len(line); {
		if isEmailStart(line, i) {
			end := scanEmail(line, i)
			out = append(out, MaskedReplacement...)
			i = end
			continue
		}
		if isDigit(line[i]) {
			start := i
			for i < len(line) && isDigit(line[i]) {
				i++
			}
			run := i - start
			switch {
			case run >= 15 && run <= 19:
				out = appendMaskedDigits(out, line[start:i], 4, 4)
			case run == 11 && line[start] == '1':
				out = appendMaskedDigits(out, line[start:i], 3, 4)
			default:
				out = append(out, line[start:i]...)
			}
			continue
		}
		out = append(out, line[i])
		i++
	}
	return out
}

func isDigit(ch byte) bool { return ch >= '0' && ch <= '9' }

func isAlpha(ch byte) bool {
	return (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z')
}

func isLocalPartChar(ch byte) bool {
	return isAlpha(ch) || isDigit(ch) ||
		ch == '.' || ch == '_' || ch == '-' || ch == '+'
}

func isDomainChar(ch byte) bool {
	return isAlpha(ch) || isDigit(ch) || ch == '-' || ch == '.'
}

// isEmailStart reports a plausible email begins at index i.
func isEmailStart(line []byte, i int) bool {
	if !isAlpha(line[i]) && !isDigit(line[i]) {
		return false
	}
	j := i
	for j < len(line) && isLocalPartChar(line[j]) {
		j++
	}
	if j == i || j >= len(line) || line[j] != '@' {
		return false
	}
	domain := j + 1
	if domain >= len(line) || (!isAlpha(line[domain]) && !isDigit(line[domain])) {
		return false
	}
	dot := -1
	for k := domain; k < len(line) && isDomainChar(line[k]); k++ {
		if line[k] == '.' && k+1 < len(line) && isAlpha(line[k+1]) {
			dot = k
		}
	}
	return dot > domain
}

// scanEmail returns the index just past the email starting at index i.
func scanEmail(line []byte, i int) int {
	j := i
	for j < len(line) && isLocalPartChar(line[j]) {
		j++
	}
	j++ // '@'
	for j < len(line) && isDomainChar(line[j]) {
		j++
	}
	return j
}

// appendMaskedDigits keeps head/tail digits and masks the middle with stars.
func appendMaskedDigits(dst, digits []byte, head, tail int) []byte {
	if head+tail >= len(digits) {
		return append(dst, MaskedReplacement...)
	}
	dst = append(dst, digits[:head]...)
	for k := 0; k < len(digits)-head-tail; k++ {
		dst = append(dst, '*')
	}
	dst = append(dst, digits[len(digits)-tail:]...)
	return dst
}
