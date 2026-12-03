package gitbackup

import (
	"bytes"
	"fmt"
	"regexp"
	"strings"

	"github.com/CarlSinclair/csuit-libs/logger"
)

// OpenOptions drives OpenDumpSecrets.
type OpenOptions struct {
	// Open decrypts one sealed value for a purpose label.
	Open func(purpose, stored string) (string, error)
	// Purposes are tried in order after the empty (shared) label.
	Purposes []string
	// HintPrefixes turn the literal that precedes a sealed value in the same
	// row (a settings key, say) into extra labels: prefix + key.
	HintPrefixes []string
}

var (
	sealedLiteral = regexp.MustCompile(`'(enc:v[12]:[A-Za-z0-9+/=_:\-]*)'`)
	prevLiteral   = regexp.MustCompile(`'((?:[^'\\]|\\.)*)',\s*$`)
)

// OpenDumpSecrets returns the SQL dump with every sealed value replaced by its
// plaintext literal, so a backup leaving our key's reach carries no value that
// only our key can open. A value that no known label opens stays sealed and is
// reported in warnings.
func OpenDumpSecrets(dump []byte, o OpenOptions) ([]byte, []string, error) {
	if o.Open == nil {
		return nil, nil, fmt.Errorf("no decryptor supplied for the sealed values in the dump")
	}
	var warnings []string
	var out bytes.Buffer
	out.Grow(len(dump))
	last := 0
	for _, m := range sealedLiteral.FindAllSubmatchIndex(dump, -1) {
		out.Write(dump[last:m[0]])
		last = m[1]
		stored := string(dump[m[2]:m[3]])
		start := m[0] - 200
		if start < 0 {
			start = 0
		}
		hint := ""
		if pm := prevLiteral.FindSubmatch(dump[start:m[0]]); pm != nil {
			hint = unescapeSQL(string(pm[1]))
		}
		labels := append([]string{""}, o.Purposes...)
		if hint != "" {
			for _, p := range o.HintPrefixes {
				labels = append(labels, p+hint)
			}
		}
		opened := false
		for _, l := range labels {
			if plain, err := o.Open(l, stored); err == nil {
				out.WriteString(quoteSQL(plain))
				opened = true
				break
			}
		}
		if !opened {
			out.Write(dump[m[0]:m[1]])
			logger.Error("backup: a sealed value (hint %q) could not be opened with any known purpose, left sealed in the dump", hint)
			warnings = append(warnings, fmt.Sprintf("sealed value near %q left sealed", hint))
		}
	}
	out.Write(dump[last:])
	return out.Bytes(), warnings, nil
}

func quoteSQL(s string) string {
	var b strings.Builder
	b.WriteByte('\'')
	for i := 0; i < len(s); i++ {
		switch c := s[i]; c {
		case 0:
			b.WriteString(`\0`)
		case '\n':
			b.WriteString(`\n`)
		case '\r':
			b.WriteString(`\r`)
		case '\\':
			b.WriteString(`\\`)
		case '\'':
			b.WriteString(`\'`)
		case 0x1a:
			b.WriteString(`\Z`)
		default:
			b.WriteByte(c)
		}
	}
	b.WriteByte('\'')
	return b.String()
}

func unescapeSQL(s string) string {
	if !strings.Contains(s, `\`) {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+1 < len(s) {
			i++
			switch s[i] {
			case 'n':
				b.WriteByte('\n')
			case 'r':
				b.WriteByte('\r')
			case '0':
				b.WriteByte(0)
			case 'Z':
				b.WriteByte(0x1a)
			default:
				b.WriteByte(s[i])
			}
			continue
		}
		b.WriteByte(s[i])
	}
	return b.String()
}
