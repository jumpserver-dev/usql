// Package terminal adapts xo/rline to the terminal interface used by usql.
package terminal

import (
	"errors"
	"os"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/gohxs/readline"
	"github.com/xo/rline"
	legacy "github.com/xo/usql/rline"
)

type editor struct {
	legacy.Rline
	session *rline.Prompt
}

// New opens the interactive editor. The handler still owns SQL continuation,
// completion and the decision about which lines to put in history.
func New(history string, options ...rline.Option) (legacy.IO, error) {
	// KoKo launches usql on a PTY with a minimal environment. rline would
	// otherwise interpret UTF-8 bytes as Meta keys and redraw on a single row.
	if os.Getenv("TERM") == "" {
		if err := os.Setenv("TERM", "xterm"); err != nil {
			return nil, err
		}
	}
	if os.Getenv("LC_ALL") == "" && os.Getenv("LC_CTYPE") == "" && os.Getenv("LANG") == "" {
		if err := os.Setenv("LC_CTYPE", "C.UTF-8"); err != nil {
			return nil, err
		}
	}
	opts := []rline.Option{
		rline.WithPrompt("", ""), rline.WithWrapMark(false),
		rline.WithManualHistory(true), rline.WithHistoryFile(history),
		rline.WithMultiline(false), rline.WithHints(false),
		rline.WithBraceInsertion(false), rline.WithBraceMatching(false),
	}
	s, err := rline.New(append(opts, options...)...)
	if err != nil {
		return nil, err
	}
	var prompt string
	e := &editor{session: s}
	e.Rline = legacy.Rline{
		Int: true, Out: s, Err: s.Stderr(), C: s.Close,
		P: func(p string) { prompt = p },
		N: func() ([]rune, error) {
			text, err := s.ReadLine(prompt)
			return []rune(text), readError(err)
		},
		Pw: func(p string) (string, error) {
			password, err := s.Password(p)
			return password, readError(err)
		},
		S: func(line string) error {
			s.AddHistory(line)
			return s.SaveHistory()
		},
	}
	return e, nil
}

func readError(err error) error {
	if errors.Is(err, rline.ErrInterrupted) {
		return legacy.ErrInterrupt
	}
	return err
}

func (e *editor) Completer(old readline.AutoCompleter) {
	if old == nil {
		e.session.SetCompleter(nil)
		return
	}
	e.session.SetCompleter(rline.CompleterFunc(func(c *rline.Completion, _ string) {
		text, cursor := c.Text(), c.Cursor()
		pos := utf8.RuneCountInString(text[:cursor])
		runes := []rune(text)
		tails, n := old.Do(runes, pos)
		head := string(runes[pos-min(pos, max(0, n)) : pos])
		for _, tail := range tails {
			if !c.AddCandidate(rline.Candidate{Replacement: head + string(tail), DeleteBefore: len(head)}) {
				break
			}
		}
	}))
}

var highlightTokens = regexp.MustCompile(`\x1b\[[0-9;]*m|[\\\[]`)

func (e *editor) SetOutput(highlight func(string) string) {
	e.session.SetHighlighter(rline.HighlighterFunc(func(line *rline.LineStyle) {
		text := line.Text()
		colored := highlight(text)
		if colored == text {
			return
		}
		// Apply Chroma's SGR attributes to the original text. SQL brackets and
		// backslashes are literal characters in rline's markup language.
		markup := highlightTokens.ReplaceAllStringFunc(colored, func(token string) string {
			if len(token) == 1 {
				return "\\" + token
			}
			sgr := strings.TrimSuffix(token[2:], "m")
			if sgr == "" {
				sgr = "0"
			}
			return `[ansi-sgr="` + sgr + `"]`
		})
		line.StyleMarkup(text, markup)
	}))
}
