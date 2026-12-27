package data

import "strings"

// ParseConnectionString splits a "Key=Value;Key=Value" connection string into a
// map with lower-case keys. As in .NET's DbConnectionStringBuilder, a value may
// be enclosed in single or double quotes to hold ';', '=' or spaces; a doubled
// quote inside stands for one quote.
func ParseConnectionString(cs string) map[string]string {
	vals := make(map[string]string)
	for {
		key, rest, ok := strings.Cut(cs, "=")
		if !ok {
			return vals
		}
		// Text before the last ';' is a part without '=': ignore it.
		key = strings.ToLower(strings.TrimSpace(key[strings.LastIndexByte(key, ';')+1:]))
		rest = strings.TrimSpace(rest)
		if val, after, ok := cutQuoted(rest); ok {
			vals[key] = val
			_, cs, _ = strings.Cut(after, ";")
			continue
		}
		var val string
		val, cs, _ = strings.Cut(rest, ";")
		vals[key] = strings.TrimSpace(val)
	}
}

// cutQuoted returns the unquoted value at the start of s and the text after it.
func cutQuoted(s string) (val, after string, ok bool) {
	if s == "" || (s[0] != '"' && s[0] != '\'') {
		return "", "", false
	}
	quote := s[:1]
	rest := s[1:]
	for {
		part, tail, found := strings.Cut(rest, quote)
		if !found {
			return "", "", false // no closing quote: not a quoted value
		}
		val += part
		if !strings.HasPrefix(tail, quote) {
			return val, tail, true
		}
		val += quote
		rest = tail[1:]
	}
}
