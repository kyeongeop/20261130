package main

// Sensitive categories produced by field-path and value-pattern matching.
const (
	categoryEmail = "EMAIL"
	categoryToken = "TOKEN"
)

// sensitiveKeys maps a normalized field name to its sensitive category.
// Matching is path based: any segment of a field path (including array
// element fields) that matches one of these keys triggers masking.
var sensitiveKeys = map[string]string{
	"email":        categoryEmail,
	"emailaddress": categoryEmail,
	"mail":         categoryEmail,

	"token":         categoryToken,
	"accesstoken":   categoryToken,
	"refreshtoken":  categoryToken,
	"idtoken":       categoryToken,
	"apikey":        categoryToken,
	"secret":        categoryToken,
	"password":      categoryToken,
	"passwd":        categoryToken,
	"authorization": categoryToken,
	"auth":          categoryToken,
	"credential":    categoryToken,
	"sessionid":     categoryToken,
	"jwt":           categoryToken,
	"bearer":        categoryToken,
	"privatekey":    categoryToken,
	"clientsecret":  categoryToken,
}

// normalizeKey lower-cases a field name and strips separators so that
// "access_token", "accessToken" and "ACCESSTOKEN" compare equally.
func normalizeKey(key string) string {
	normalized := make([]byte, 0, len(key))
	for index := 0; index < len(key); index++ {
		char := key[index]
		switch {
		case char >= 'A' && char <= 'Z':
			normalized = append(normalized, char+('a'-'A'))
		case char == '_' || char == '-':
			continue
		default:
			normalized = append(normalized, char)
		}
	}
	return string(normalized)
}

// classifyField returns the sensitive category for a field path, or an
// empty string when the path is not sensitive. The last matching path
// segment wins, mirroring how nested objects shadow their parents.
func classifyField(path []string) string {
	category := ""
	for _, segment := range path {
		if matched, ok := sensitiveKeys[normalizeKey(segment)]; ok {
			category = matched
		}
	}
	return category
}

// classifyValue recognizes sensitive values by pattern so that emails and
// tokens are still masked when they appear under non-sensitive keys, for
// example inside generic arrays or free-form log message fields.
func classifyValue(value string) string {
	if isEmail(value) {
		return categoryEmail
	}
	if isToken(value) {
		return categoryToken
	}
	return ""
}

func isEmail(value string) bool {
	at := indexOfByte(value, '@')
	if at <= 0 || at == len(value)-1 || indexOfByte(value[at+1:], '@') >= 0 {
		return false
	}
	domain := value[at+1:]
	dot := indexOfByte(domain, '.')
	if dot <= 0 || dot == len(domain)-1 {
		return false
	}
	return isTokenText(value[:at]) && validDomain(domain)
}

func validDomain(domain string) bool {
	started := false
	for index := 0; index < len(domain); index++ {
		char := domain[index]
		if char == '.' {
			if !started {
				return false
			}
			started = false
			continue
		}
		if !isTokenTextChar(char) && char != '-' {
			return false
		}
		started = true
	}
	return started
}

// isToken covers JWTs, long hex secrets and well-known credential prefixes.
func isToken(value string) bool {
	if len(value) < 8 {
		return false
	}
	if isJWT(value) || isHexSecret(value) {
		return true
	}
	prefixes := []string{
		"Bearer ", "bearer ",
		"ghp_", "gho_", "ghu_", "ghs_", "ghr_",
		"xoxb-", "xoxp-", "xoxa-",
		"AKIA", "ASIA",
		"sk-", "rk-",
	}
	for _, prefix := range prefixes {
		if hasPrefix(value, prefix) && len(value) > len(prefix)+4 {
			return true
		}
	}
	return false
}

// isJWT matches three base64url segments with a base64-encoded JSON header,
// which by definition starts with "eyJ".
func isJWT(value string) bool {
	firstDot := indexOfByte(value, '.')
	if firstDot < 0 {
		return false
	}
	secondDot := indexOfByte(value[firstDot+1:], '.')
	if secondDot < 0 {
		return false
	}
	secondDot += firstDot + 1
	if indexOfByte(value[secondDot+1:], '.') >= 0 {
		return false
	}
	header := value[:firstDot]
	if !hasPrefix(header, "eyJ") {
		return false
	}
	payload := value[firstDot+1 : secondDot]
	signature := value[secondDot+1:]
	return len(payload) > 0 && len(signature) > 0 &&
		isBase64URL(header) && isBase64URL(payload) && isBase64URL(signature)
}

func isHexSecret(value string) bool {
	if len(value) < 32 {
		return false
	}
	for index := 0; index < len(value); index++ {
		if !isHexChar(value[index]) {
			return false
		}
	}
	return true
}

func isBase64URL(value string) bool {
	for index := 0; index < len(value); index++ {
		char := value[index]
		if !isTokenTextChar(char) && char != '-' && char != '_' && char != '=' {
			return false
		}
	}
	return true
}

func isHexChar(char byte) bool {
	return (char >= '0' && char <= '9') ||
		(char >= 'a' && char <= 'f') ||
		(char >= 'A' && char <= 'F')
}

func isTokenText(value string) bool {
	for index := 0; index < len(value); index++ {
		if !isTokenTextChar(value[index]) {
			return false
		}
	}
	return len(value) > 0
}

func isTokenTextChar(char byte) bool {
	return (char >= 'a' && char <= 'z') ||
		(char >= 'A' && char <= 'Z') ||
		(char >= '0' && char <= '9') ||
		char == '!' || char == '#' || char == '$' || char == '%' ||
		char == '&' || char == '\'' || char == '*' || char == '+' ||
		char == '/' || char == '=' || char == '?' || char == '^' ||
		char == '_' || char == '`' || char == '{' || char == '|' ||
		char == '}' || char == '~' || char == '-' || char == '.'
}

func indexOfByte(value string, target byte) int {
	for index := 0; index < len(value); index++ {
		if value[index] == target {
			return index
		}
	}
	return -1
}

func hasPrefix(value, prefix string) bool {
	if len(value) < len(prefix) {
		return false
	}
	return value[:len(prefix)] == prefix
}
