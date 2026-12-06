package pgwire

import (
	"fmt"
	"strings"
	"unicode"
)

type queryKind int

const (
	queryReadOnly queryKind = iota
	querySessionNoop
)

// classifyQuery validates that sqlText is a single read-only SQL statement or
// a benign PostgreSQL session/transaction command (SET, BEGIN, COMMIT, etc.).
func classifyQuery(sqlText string) (string, queryKind, error) {
	cleaned, err := stripLeadingCommentsAndSpace(sqlText)
	if err != nil {
		return "", 0, err
	}
	cleaned = strings.TrimRightFunc(cleaned, unicode.IsSpace)
	cleaned = strings.TrimSuffix(cleaned, ";")
	cleaned = strings.TrimRightFunc(cleaned, unicode.IsSpace)
	if cleaned == "" {
		return "", 0, fmt.Errorf("empty SQL query")
	}

	if hasSemicolonOutsideLiterals(cleaned) {
		return "", 0, fmt.Errorf("multiple SQL statements are not allowed")
	}

	keyword := firstKeyword(cleaned)
	switch keyword {
	case "SELECT", "WITH", "EXPLAIN", "SHOW", "DESCRIBE":
		return cleaned, queryReadOnly, nil
	case "SET", "BEGIN", "START", "COMMIT", "END", "ROLLBACK", "DISCARD", "DEALLOCATE", "CLOSE":
		return cleaned, querySessionNoop, nil
	default:
		return "", 0, fmt.Errorf("statement type %q is not allowed on read-only endpoint", keyword)
	}
}

func stripLeadingCommentsAndSpace(s string) (string, error) {
	i := 0
	for i < len(s) {
		if unicode.IsSpace(rune(s[i])) {
			i++
			continue
		}
		if strings.HasPrefix(s[i:], "--") {
			nl := strings.IndexByte(s[i:], '\n')
			if nl == -1 {
				return "", nil
			}
			i += nl + 1
			continue
		}
		if strings.HasPrefix(s[i:], "/*") {
			end := strings.Index(s[i+2:], "*/")
			if end == -1 {
				return "", fmt.Errorf("unterminated block comment")
			}
			i += 2 + end + 2
			continue
		}
		break
	}
	return s[i:], nil
}

func hasSemicolonOutsideLiterals(s string) bool {
	inSingleQuote := false
	inDoubleQuote := false
	for i := 0; i < len(s); i++ {
		ch := s[i]
		if ch == '\'' && !inDoubleQuote {
			if inSingleQuote && i+1 < len(s) && s[i+1] == '\'' {
				i++
				continue
			}
			inSingleQuote = !inSingleQuote
			continue
		}
		if ch == '"' && !inSingleQuote {
			if inDoubleQuote && i+1 < len(s) && s[i+1] == '"' {
				i++
				continue
			}
			inDoubleQuote = !inDoubleQuote
			continue
		}
		if ch == ';' && !inSingleQuote && !inDoubleQuote {
			return true
		}
	}
	return false
}

func firstKeyword(s string) string {
	end := 0
	for end < len(s) && (unicode.IsLetter(rune(s[end])) || s[end] == '_') {
		end++
	}
	return strings.ToUpper(s[:end])
}
