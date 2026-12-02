package tui

import (
	"path/filepath"
	"strings"

	"github.com/alecthomas/chroma/v2"
	"github.com/alecthomas/chroma/v2/lexers"
	"github.com/charmbracelet/x/ansi"
)

// tok is a run of code in one color.
type tok struct {
	text string
	c    rgb
}

// highlightMax is the largest source that is colored; past it a file shows as plain text. Lexers are
// regular expressions, and a large or hostile file must not hold up a frame.
const highlightMax = 512 << 10

// tabWidth is how many columns a tab in source code takes.
const tabWidth = 4

// lexerFor picks the language of a file from its name, or, for a file without an extension (a script),
// from its first line. nil means plain text.
func lexerFor(name, src string) chroma.Lexer {
	if l := lexers.Match(filepath.Base(name)); l != nil {
		return l
	}
	if filepath.Ext(name) == "" && strings.HasPrefix(src, "#!") {
		return lexers.Analyse(src[:min(len(src), 4096)])
	}
	return nil
}

// lexerNamed is the lexer for a Markdown fence's language ("go", "ts", "sh"), or nil.
func lexerNamed(lang string) chroma.Lexer {
	if lang == "" {
		return nil
	}
	if l := lexers.Get(lang); l != nil {
		return l
	}
	return lexers.Match("x." + lang)
}

// highlight splits clean source into lines of colored runs. The text must already have had its
// control characters taken out; tabs are expanded here, so columns line up as in an editor.
func highlight(src string, l chroma.Lexer) [][]tok {
	src = expandTabs(src)
	var flat []tok
	if l != nil && len(src) <= highlightMax {
		if it, err := chroma.Coalesce(l).Tokenise(nil, src); err == nil {
			for t := it(); t != chroma.EOF; t = it() {
				flat = append(flat, tok{t.Value, syntaxColor(t.Type, t.Value)})
			}
		}
	}
	if flat == nil {
		flat = []tok{{src, cInk}}
	}
	lines := [][]tok{nil}
	for _, t := range flat {
		parts := strings.Split(t.text, "\n")
		for i, p := range parts {
			if i > 0 {
				lines = append(lines, nil)
			}
			if p != "" {
				lines[len(lines)-1] = append(lines[len(lines)-1], tok{p, t.c})
			}
		}
	}
	if n := len(lines); n > 1 && lines[n-1] == nil {
		lines = lines[:n-1] // the file's last newline ends a line, it does not start one
	}
	return lines
}

// expandTabs replaces each tab with the spaces up to the next tab stop.
func expandTabs(s string) string {
	if !strings.Contains(s, "\t") {
		return s
	}
	var b strings.Builder
	col := 0
	for _, c := range s {
		switch c {
		case '\t':
			n := tabWidth - col%tabWidth
			b.WriteString(strings.Repeat(" ", n))
			col += n
		case '\n':
			b.WriteRune(c)
			col = 0
		default:
			b.WriteRune(c)
			col++
		}
	}
	return b.String()
}

// The colors of VS Code's Dark+ and Light+ themes, in the order of syntaxPalette's fields.
type syntaxPalette struct {
	keyword, control, typ, function, variable, constant, str, escape, regex, number, comment, tag, attr,
	inserted, deleted rgb
}

var (
	darkPlus = syntaxPalette{
		keyword: rgb{0x56, 0x9c, 0xd6}, control: rgb{0xc5, 0x86, 0xc0}, typ: rgb{0x4e, 0xc9, 0xb0},
		function: rgb{0xdc, 0xdc, 0xaa}, variable: rgb{0x9c, 0xdc, 0xfe}, constant: rgb{0x4f, 0xc1, 0xff},
		str: rgb{0xce, 0x91, 0x78}, escape: rgb{0xd7, 0xba, 0x7d}, regex: rgb{0xd1, 0x69, 0x69},
		number: rgb{0xb5, 0xce, 0xa8}, comment: rgb{0x6a, 0x99, 0x55}, tag: rgb{0x56, 0x9c, 0xd6},
		attr: rgb{0x9c, 0xdc, 0xfe}, inserted: rgb{0x81, 0xb8, 0x8b}, deleted: rgb{0xc7, 0x4e, 0x39},
	}
	lightPlus = syntaxPalette{
		keyword: rgb{0x00, 0x00, 0xff}, control: rgb{0xaf, 0x00, 0xdb}, typ: rgb{0x26, 0x7f, 0x99},
		function: rgb{0x79, 0x5e, 0x26}, variable: rgb{0x00, 0x10, 0x80}, constant: rgb{0x00, 0x70, 0xc1},
		str: rgb{0xa3, 0x15, 0x15}, escape: rgb{0xee, 0x00, 0x00}, regex: rgb{0x81, 0x1f, 0x3f},
		number: rgb{0x09, 0x86, 0x58}, comment: rgb{0x00, 0x80, 0x00}, tag: rgb{0x80, 0x00, 0x00},
		attr: rgb{0xe5, 0x00, 0x00}, inserted: rgb{0x09, 0x86, 0x58}, deleted: rgb{0xa3, 0x15, 0x15},
	}
)

// syn is the palette of the current theme; useTheme sets it.
var syn = darkPlus

// controlWords are the keywords VS Code colors as control flow rather than as declarations, across the
// common languages. Chroma has one token type for both.
var controlWords = map[string]bool{
	"if": true, "else": true, "elif": true, "for": true, "foreach": true, "while": true, "do": true,
	"switch": true, "case": true, "default": true, "break": true, "continue": true, "return": true,
	"goto": true, "try": true, "catch": true, "except": true, "finally": true, "throw": true, "raise": true,
	"yield": true, "await": true, "import": true, "from": true, "export": true, "package": true,
	"defer": true, "go": true, "select": true, "fallthrough": true, "match": true, "loop": true,
	"when": true, "with": true, "as": true, "require": true, "include": true, "using": true, "then": true,
	"fi": true, "done": true, "esac": true, "in": true, "until": true, "unless": true, "end": true,
}

// syntaxColor is the color VS Code gives a token of this type.
func syntaxColor(t chroma.TokenType, text string) rgb {
	switch {
	case t.InCategory(chroma.Comment):
		if t == chroma.CommentPreproc || t == chroma.CommentPreprocFile {
			return syn.control
		}
		return syn.comment
	case t == chroma.KeywordType:
		return syn.typ
	case t == chroma.KeywordNamespace:
		return syn.control
	case t.InCategory(chroma.Keyword):
		if controlWords[strings.TrimSpace(text)] {
			return syn.control
		}
		return syn.keyword
	case t == chroma.LiteralStringEscape, t == chroma.LiteralStringInterpol:
		return syn.escape
	case t == chroma.LiteralStringRegex:
		return syn.regex
	case t.InSubCategory(chroma.LiteralString):
		return syn.str
	case t.InSubCategory(chroma.LiteralNumber):
		return syn.number
	case t.InSubCategory(chroma.NameFunction), t == chroma.NameDecorator:
		return syn.function
	case t == chroma.NameBuiltinPseudo:
		return syn.keyword
	case t.InSubCategory(chroma.NameBuiltin):
		return syn.function
	case t == chroma.NameClass, t == chroma.NameNamespace, t == chroma.NameException:
		return syn.typ
	case t == chroma.NameTag:
		return syn.tag
	case t == chroma.NameAttribute:
		return syn.attr
	case t == chroma.NameConstant:
		return syn.constant
	case t.InSubCategory(chroma.NameVariable), t == chroma.NameProperty, t == chroma.NameOther:
		return syn.variable
	case t == chroma.GenericHeading, t == chroma.GenericSubheading:
		return syn.keyword
	case t == chroma.GenericInserted:
		return syn.inserted
	case t == chroma.GenericDeleted:
		return syn.deleted
	}
	return cInk
}

// codeLayout lays out highlighted lines in w cells: with a line-number gutter when numbers is set,
// and long lines wrapped onto continuation rows that leave the gutter blank.
func codeLayout(lines [][]tok, w int, numbers bool, bg rgb) []string {
	gutter := 0
	if numbers {
		gutter = len(itoa(max(1, len(lines)))) + 3 // "123 │ "
	}
	tw := max(4, w-gutter)
	var out []string
	for n, line := range lines {
		g := ""
		if numbers {
			g = paint(cFaint, bg, padLeft(itoa(n+1), gutter-3)+" │ ")
		}
		row, used := g, 0
		for _, t := range line {
			text := t.text
			for used+width(text) > tw {
				cut := truncateCells(text, tw-used)
				row += paint(t.c, bg, cut)
				out = append(out, pad(row, w, bg))
				text = text[len(cut):]
				row, used = "", 0
				if numbers {
					row = paint(cFaint, bg, strings.Repeat(" ", gutter-2)+"│ ")
				}
			}
			row += paint(t.c, bg, text)
			used += width(text)
		}
		out = append(out, pad(row, w, bg))
	}
	return out
}

// truncateCells cuts s to at most n cells, but always to at least one character, so a wide character
// in a one-cell gap still moves on.
func truncateCells(s string, n int) string {
	if n > 0 {
		if cut := ansi.Truncate(s, n, ""); cut != "" {
			return cut
		}
	}
	for i := range s {
		if i > 0 {
			return s[:i]
		}
	}
	return s
}

func padLeft(s string, n int) string { return strings.Repeat(" ", max(0, n-len(s))) + s }
