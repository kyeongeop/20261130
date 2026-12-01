package evaluation

import "encoding/json"

// Digest returns a stable FNV-1a digest of the canonical JSON representation.
// It binds a history entry to the exact rule and case set content.
func Digest(value any) string {
	data, err := json.Marshal(value)
	if err != nil {
		return ""
	}

	const offset64 uint64 = 14695981039346656037
	const prime64 uint64 = 1099511628211
	hash := offset64
	for _, b := range data {
		hash ^= uint64(b)
		hash *= prime64
	}

	const hexDigits = "0123456789abcdef"
	out := make([]byte, 16)
	for i := 15; i >= 0; i-- {
		out[i] = hexDigits[hash&0xf]
		hash >>= 4
	}
	return string(out)
}
