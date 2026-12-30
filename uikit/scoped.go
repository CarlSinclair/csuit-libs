package uikit

import (
	"regexp"
	"strings"

	"github.com/CarlSinclair/csuit-libs/logger"
)

// ScopedCSS is the name of the sheet with the shared looks below .ui-scope only,
// for a product whose own style sheet uses the same class names for other things.
// The product loads it before its own sheet and wraps a shared page or part in
// an element with the class ui-scope.
const ScopedCSS = "ui-scoped.css"

var (
	scopedSheets = []string{"ui-tokens.css", "ui-shell.css", "ui-components.css", "ui-tswitch.css"}
	cssImport    = regexp.MustCompile(`@import[^;]*;`)
	cssRoot      = regexp.MustCompile(`:root\s*\{`)
)

func scopedCSS() []byte {
	var inside, outside strings.Builder
	for _, name := range scopedSheets {
		b, err := files.ReadFile(name)
		if err != nil {
			logger.Error("uikit: reading %s for the scoped sheet failed: %v", name, err)
			continue
		}
		rest := cssImport.ReplaceAllString(string(b), "")
		for {
			i := strings.Index(rest, "@keyframes")
			if i < 0 {
				break
			}
			end := blockEnd(rest, i)
			if end < 0 {
				logger.Error("uikit: %s has an unclosed animation", name)
				break
			}
			outside.WriteString(rest[i:end] + "\n")
			rest = rest[:i] + rest[end:]
		}
		inside.WriteString(cssRoot.ReplaceAllString(rest, "&{") + "\n")
	}
	return []byte(outside.String() + ".ui-scope{\n" + inside.String() + "}\n")
}

// blockEnd is where the block that opens after from ends.
func blockEnd(s string, from int) int {
	depth := 0
	for i := from; i < len(s); i++ {
		switch s[i] {
		case '{':
			depth++
		case '}':
			if depth--; depth == 0 {
				return i + 1
			}
		}
	}
	return -1
}
