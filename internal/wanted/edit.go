package wanted

import (
	"fmt"
	"slices"
	"strings"

	"github.com/BurntSushi/toml"
)

// This file edits TOML text without reformatting it. It expects valid TOML, and
// its callers check that the result means what they want.

// statement is a stretch of whole lines in a TOML document: a heading, a key
// with its value, or a blank or comment line.
type statement struct {
	start, end int      // its place in the document, with its newline
	key        toml.Key // the full key it sets, or the heading's; nil if blank
	isHeading  bool
	// The place of a key's value in the document, from the equals sign up to
	// the comment or newline.
	valueStart, valueEnd int
}

const byteOrderMark = "\ufeff"

func statements(text string) []statement {
	var all []statement
	var heading toml.Key
	start := 0
	if strings.HasPrefix(text, byteOrderMark) {
		start = len(byteOrderMark)
	}
	for start < len(text) {
		s := scanStatement(text, start)
		line := text[s.start:s.end]
		var data map[string]any
		if meta, err := toml.Decode(line, &data); err == nil && len(meta.Keys()) > 0 {
			s.key = meta.Keys()[0]
			s.isHeading = strings.HasPrefix(strings.TrimSpace(line), "[")
			if s.isHeading {
				heading = s.key
			} else {
				s.key = slices.Concat(heading, s.key)
			}
		}
		all = append(all, s)
		start = s.end
	}
	return all
}

// scanStatement finds the statement that begins at start. Newlines within
// strings and brackets do not end it.
func scanStatement(text string, start int) statement {
	s := statement{start: start}
	depth := 0
	for i := start; i < len(text); {
		switch c := text[i]; c {
		case '\n':
			if depth == 0 {
				if s.valueEnd == 0 {
					s.valueEnd = i
				}
				s.end = i + 1
				return s
			}
			i++
		case '#':
			if depth == 0 {
				s.valueEnd = i
			}
			if length := strings.IndexByte(text[i:], '\n'); length >= 0 {
				i += length
			} else {
				i = len(text)
			}
		case '"', '\'':
			i = stringEnd(text, i)
		default:
			switch c {
			case '[', '{':
				depth++
			case ']', '}':
				depth--
			case '=':
				if s.valueStart == 0 {
					s.valueStart = i + 1
				}
			}
			i++
		}
	}
	if s.valueEnd == 0 {
		s.valueEnd = len(text)
	}
	s.end = len(text)
	return s
}

// stringEnd returns the position after the string whose opening quote is at
// start.
func stringEnd(text string, start int) int {
	quote := text[start : start+1]
	delimiter := quote
	if triple := strings.Repeat(quote, 3); strings.HasPrefix(text[start:], triple) {
		delimiter = triple
	}
	for i := start + len(delimiter); i < len(text); i++ {
		if quote == `"` && text[i] == '\\' {
			i++
			continue
		}
		if !strings.HasPrefix(text[i:], delimiter) {
			continue
		}
		i += len(delimiter)
		// A multi-line string can end in quotes of its own.
		for len(delimiter) == 3 && strings.HasPrefix(text[i:], quote) {
			i++
		}
		return i
	}
	return len(text)
}

// setEntry gives name the value track in the packages table.
func setEntry(text, name, track string) string {
	entry := toml.Key{packagesKey, name}
	line := fmt.Sprintf("%s = %q\n", name, track)
	insertAt := -1 // after the packages table's last key, or else its heading
	inTable, hasHeading := false, false
	for _, s := range statements(text) {
		if s.isHeading {
			inTable, hasHeading = slices.Equal(s.key, entry[:1]), true
		}
		if !s.isHeading && slices.Equal(s.key, entry) {
			old := text[s.valueStart:s.valueEnd]
			value := strings.TrimSpace(old)
			if value == `"`+track+`"` || value == `'`+track+`'` {
				return text
			}
			return text[:s.valueStart] + strings.Replace(old, value, `"`+track+`"`, 1) + text[s.valueEnd:]
		}
		if inTable && s.key != nil {
			insertAt = s.end
		}
		// Keys such as packages.jq rule out a heading for the table.
		if !hasHeading && len(s.key) > 1 && s.key[0] == packagesKey {
			insertAt = s.end
			line = fmt.Sprintf("%s = %q\n", entry, track)
		}
	}
	if insertAt >= 0 {
		return endLine(text[:insertAt]) + line + text[insertAt:]
	}
	if text != "" {
		text = endLine(text) + "\n"
	}
	return text + "[" + packagesKey + "]\n" + line
}

func endLine(text string) string {
	if strings.HasSuffix(text, "\n") {
		return text
	}
	return text + "\n"
}

// removeEntry deletes name's line from the packages table.
func removeEntry(text, name string) string {
	for _, s := range statements(text) {
		if !s.isHeading && slices.Equal(s.key, toml.Key{packagesKey, name}) {
			return text[:s.start] + text[s.end:]
		}
	}
	return text
}
