package masking

const hexDigits = "0123456789abcdef"

func hashValue(text string) string {
	const (
		offset64 = 14695981039346656037
		prime64  = 1099511628211
	)

	hash := uint64(offset64)
	for i := 0; i < len(text); i++ {
		hash ^= uint64(text[i])
		hash *= prime64
	}

	encoded := make([]byte, 16)
	for i := 0; i < 8; i++ {
		shift := uint(56 - 8*i)
		octet := byte(hash >> shift)
		encoded[2*i] = hexDigits[octet>>4]
		encoded[2*i+1] = hexDigits[octet&0x0f]
	}
	return "sha256:" + string(encoded)
}
