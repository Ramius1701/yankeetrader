package door

import (
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/robbiew/yankeetrader/internal/game"
	"github.com/robbiew/yankeetrader/internal/store"
)

func TestBrightColorsByMeaning(t *testing.T) {
	const (
		plain  = "\x1b[0;37m"
		label  = "\x1b[0;36m"
		name   = "\x1b[0;1;36m"
		value  = "\x1b[0;1;37m"
		choice = "\x1b[0;1;33m"
		good   = "\x1b[0;1;32m"
		warn   = "\x1b[0;1;31m"
	)
	for _, c := range []struct {
		format string
		args   []any
		want   string
	}{
		{"\r\nSector: %d\r\n", []any{9}, "\r\n" + label + "Sector: " + value + "9\r\n" + plain},
		{"Warps lead to: %s\r\n", []any{"1, 2"}, label + "Warps lead to: " + choice + "1, 2\r\n" + plain},
		{"Moved to sector %d.\r\n", []any{2}, good + "Moved to sector " + value + "2" + good + ".\r\n" + plain},
		{"Hostile defense cleared in sector %d.\r\n", []any{2}, good + "Hostile defense cleared in sector " + value + "2" + good + ".\r\n" + plain},
		{"** %d SECTOR MINES! **\r\n", []any{5}, warn + "** " + value + "5" + warn + " SECTOR MINES! **\r\n" + plain},
		{"GENESIS ends season %d and replaces the ENTIRE universe. Your result will be saved.\r\n", []any{1}, warn + "GENESIS ends season " + value + "1" + warn + " and replaces the ENTIRE universe. Your result will be saved.\r\n" + plain},
		{"Attack cancelled.\r\n", nil, plain + "Attack cancelled.\r\n" + plain},
		{"%s\r\n", []any{errors.New("cargo is full")}, warn + "cargo is full\r\n" + plain},
		// Players choose aliases and messages; their words never pick a color.
		{"%s\r\n", []any{"No news."}, plain + "No news.\r\n" + plain},
		{"From: %s\r\n%s\r\n", []any{"Hostile", "destroyed!"}, label + "From: " + name + "Hostile\r\n" + value + "destroyed!\r\n" + plain},
		// Typed input follows a prompt in white.
		{"\r\nTime: %s  %s ", []any{"29:54", "Main Command (?=Help)?"}, "\r\n" + label + "Time: " + value + "29:54" + "  " + name + "Main Command " + choice + "(?=Help)" + name + "? " + value},
		{"%s", []any{"Buy this? [y/N] "}, name + "Buy this? " + choice + "[y/N] " + value},
		// DOS color requests are dropped; cursor control is untouched.
		{"\x1b[0;%d;40m", []any{33}, ""},
		{"\x1b[23;1H", nil, "\x1b[23;1H"},
		{"\r\n", nil, "\r\n"},
	} {
		if got := brighten(c.format, c.args...); got != c.want {
			t.Errorf("%q\n got %q\nwant %q", c.format, got, c.want)
		}
	}
}

// Every literal format in the door, including those no scenario reaches, must
// keep its exact text and number of values.
func TestBrightKeepsEveryMessage(t *testing.T) {
	files, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	checked := 0
	for _, entry := range files {
		if !strings.HasSuffix(entry.Name(), ".go") || strings.HasSuffix(entry.Name(), "_test.go") {
			continue
		}
		parsed, err := parser.ParseFile(token.NewFileSet(), entry.Name(), nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(parsed, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok || len(call.Args) == 0 {
				return true
			}
			fn, ok := call.Fun.(*ast.SelectorExpr)
			text, isLiteral := call.Args[0].(*ast.BasicLit)
			if !ok || fn.Sel.Name != "Printf" || !isLiteral || call.Ellipsis.IsValid() {
				return true
			}
			format, err := strconv.Unquote(text.Value)
			if err != nil {
				t.Fatal(err)
			}
			args := []any{}
			for _, verb := range formatVerb.FindAllString(format, -1) {
				switch verb[len(verb)-1] {
				case '%':
				case 's', 'v':
					args = append(args, "Sample")
				case 'f':
					args = append(args, 1.5)
				case 't':
					args = append(args, true)
				default:
					args = append(args, 7)
				}
			}
			if len(args) != len(call.Args)-1 {
				t.Errorf("%s: %q has %d values, found %d verbs", entry.Name(), format, len(call.Args)-1, len(args))
			}
			out := brighten(format, args...)
			want := sgr.ReplaceAllString(fmt.Sprintf(format, args...), "")
			if got := sgr.ReplaceAllString(out, ""); got != want {
				t.Errorf("%s: %q became %q", entry.Name(), want, got)
			}
			if !strings.Contains(format, "\x1b") && strings.TrimSpace(want) != "" && !strings.Contains(out, "\x1b[0;") {
				t.Errorf("%s: %q is not colored", entry.Name(), format)
			}
			checked++
			return true
		})
	}
	if checked < 250 {
		t.Fatalf("only %d messages found", checked)
	}
}

type brightScripted struct{ scripted }

func (s *brightScripted) Printf(f string, a ...any) error {
	_, err := s.output.WriteString(brighten(f, a...))
	return err
}

// The same session in both schemes shows the same text, and the bright one
// never falls back to the dim red or green the DOS screens used.
func TestBrightSessionMatchesClassicText(t *testing.T) {
	play := func(bright bool) string {
		st := store.Store{Dir: t.TempDir()}
		now := time.Now().UTC()
		w, err := game.New(now, 36, 32)
		if err != nil {
			t.Fatal(err)
		}
		if err = st.Create(w); err != nil {
			t.Fatal(err)
		}
		term := &brightScripted{scripted{lines: []string{"", "", "Captain", "y", "n", "", "", "i", "?", "", "s", "m 999", "q", "y"}}}
		var terminal Terminal = term
		if !bright {
			terminal = &term.scripted
		}
		s := Session{disruptionRandom: func() float64 { return .99 }, Store: st, Terminal: terminal, Identity: "one", Alias: "Captain", Classic: true, ANSI: true, Bright: bright, Deadline: time.Now().Add(time.Hour)}
		if err = s.Run(); err != nil {
			t.Fatal(err)
		}
		return term.output.String()
	}
	classic, bright := play(false), play(true)
	clock := strings.NewReplacer("59:59", "60:00", "59:58", "60:00", "59:57", "60:00")
	if a, b := clock.Replace(sgr.ReplaceAllString(classic, "")), clock.Replace(sgr.ReplaceAllString(bright, "")); a != b {
		t.Fatal("the bright session shows different text")
	}
	if !strings.Contains(classic, "\x1b[0;31m") || !strings.Contains(classic, "\x1b[0;32m") {
		t.Fatal("classic colors changed")
	}
	start := strings.Index(bright, "[ Info ]")
	if start < 0 {
		t.Fatal("information screen missing")
	}
	for _, dim := range []string{"\x1b[0;31m", "\x1b[0;32m", "\x1b[0;32;40m", "\x1b[0;31;40m"} {
		if strings.Contains(bright[start:], dim) {
			t.Errorf("bright session uses %q", dim)
		}
	}
}

func TestBrightClockKeepsInputColumn(t *testing.T) {
	term := &scripted{}
	s := Session{Terminal: term, Bright: true, Deadline: time.Now().Add(100 * time.Second)}
	if err := s.refreshClassicClock(4, 22, 3, 3); err != nil {
		t.Fatal(err)
	}
	if out := term.output.String(); !strings.Contains(out, "\x1b[0;1;37m") || strings.Contains(out, "\x1b[0;32m") {
		t.Fatalf("clock would dim the typed command: %q", out)
	}
}
