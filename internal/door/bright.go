package door

import (
	"fmt"
	"regexp"
	"strings"
)

// The bright scheme colors text by meaning as it leaves the door, so the
// messages themselves, and the DOS colors they ask for, stay untouched.
// Bold plus a base color also works with traditional BBS ANSI interpreters.
const (
	brightPlain  = "37"
	brightLabel  = "36"
	brightName   = "1;36"
	brightValue  = "1;37"
	brightChoice = "1;33"
	brightGood   = "1;32"
	brightWarn   = "1;31"
)

var (
	sgrOnly     = regexp.MustCompile(`^(?:\x1b\[[0-9;]*m)+$`)
	formatVerb  = regexp.MustCompile(`%[-+# 0]*[0-9]*(?:\.[0-9]+)?[a-zA-Z%]`)
	leadingNum  = regexp.MustCompile(`^[-+]?[0-9]`)
	headingLine = regexp.MustCompile(`^\s*(?:<.*>|[^%]*[A-Za-z)]:)\s*$`)
	ruleLine    = regexp.MustCompile(`^[\s=*-]+$`)
	promptEnd   = regexp.MustCompile(`(?:[?>\]:]|Non-stop)\s*$`)

	// Order matters: these outcomes are good despite naming a danger.
	goodFirst = regexp.MustCompile(`(?i)defense cleared|HQ victory|defeated the xannor|scanner installed and saved|safely disposed|replacement ship has been built`)
	// Commands that changed nothing are neither good news nor a danger.
	neutralFirst = regexp.MustCompile(`(?i)cancelled|thrusters saved|no credits paid|^land \(|autopilot stopped|no information available`)
	warnText     = regexp.MustCompile(`(?i)^\*\* alert|entire universe|bombardment|aftermath saved|plasma death|hostile|destroyed|denied|rejected|refuse|warning|disruption|meltdown|black hole|\*-black|deactivated \*|exploded|sector mines|fighters belonging|has detected|invalid|not found|full!|not enough|enough credits|unavailable|not available|cannot|can afford it|plague|civil war|xannor (?:assault|lost|revenge|battle)|\blost\b|losses|don'?t (?:own|have any|need)|do not have|enter a (?:whole|positive|nonnegative)|printable|choose t or y|forced (?:defense|landing)|dangerous|no course reached|limit capped`)
	goodText     = regexp.MustCompile(`(?i)\bsaved\b|successful|purchased|moved (?:in)?to|sold!|collected|created|made a planet|safe sector|joined|transferred|has returned|has been (?:built|recorded)|^done\.|loaded;|increased|strength now|safe travels|it's yours|spies hired|\bwon\b`)

	helpKey = regexp.MustCompile(`(?:^|  )(\[ENTER\]|[!-~]) - `)

	// Menu keys, numbers and "Label:" names inside literal text.
	brightToken = regexp.MustCompile(`(\[[^\]\r\n]{1,10}\]|^ *[0-9]{1,2}\)|  +[0-9]{1,2}\)|^[0-9A-Z$!] - |\(\?=[Hh]elp\))|(\b[0-9][0-9.,:/%]*)|(\b[A-Za-z][A-Za-z #&'()/]*\.*:)`)
)

// brighten formats like fmt.Sprintf and adds colors. Removing its color
// sequences always gives the same text. Every result sets the color it needs,
// so nothing depends on what an earlier message left behind.
func brighten(format string, args ...any) string {
	plain := fmt.Sprintf(format, args...)
	if sgrOnly.MatchString(plain) {
		return "" // a DOS color request
	}
	if strings.ContainsRune(plain, 0x1b) || strings.TrimSpace(plain) == "" {
		return plain // a drawn screen, cursor control, music or a blank line
	}
	// A complete message passed through "%s" is colored like a format. An
	// error is always a refusal or a fault.
	pure := strings.TrimSpace(format) == "%s" && len(args) == 1
	if pure {
		if _, failed := args[0].(error); failed {
			return colored(brightWarn, plain) + "\x1b[0;" + brightPlain + "m"
		}
		format, args = strings.ReplaceAll(plain, "%", "%%"), nil
	}
	lines := strings.SplitAfter(format, "\n")
	last := len(lines) - 1
	prompt := promptEnd.MatchString(plain) && !strings.HasSuffix(plain, "\n")
	var b strings.Builder
	for i, line := range lines {
		if line == "" {
			continue
		}
		verbs := 0
		for _, verb := range formatVerb.FindAllString(line, -1) {
			if verb != "%%" {
				verbs++
			}
		}
		if verbs > len(args) {
			return plain // a mistaken format; show it unchanged
		}
		brightLine(&b, line, args[:verbs], prompt && i == last)
		args = args[verbs:]
	}
	if len(args) != 0 {
		return plain
	}
	if prompt {
		b.WriteString("\x1b[0;" + brightValue + "m") // what the caller types
	} else {
		b.WriteString("\x1b[0;" + brightPlain + "m")
	}
	return b.String()
}

func brightLine(b *strings.Builder, line string, args []any, prompt bool) {
	literal := formatVerb.ReplaceAllString(line, "")
	base, accent := brightPlain, true
	switch {
	case prompt:
		base = brightName
	case neutralFirst.MatchString(literal):
	case goodFirst.MatchString(literal):
		base, accent = brightGood, false
	case warnText.MatchString(literal):
		base, accent = brightWarn, false
	case goodText.MatchString(literal):
		base, accent = brightGood, false
	case ruleLine.MatchString(literal) && strings.ContainsAny(literal, "=-*") && len(args) == 0:
		base, accent = brightLabel, false
	case headingLine.MatchString(line):
		base, accent = brightName, false
	}
	at := 0
	before := ""
	for _, span := range formatVerb.FindAllStringIndex(line, -1) {
		verb := line[span[0]:span[1]]
		if verb == "%%" {
			continue
		}
		before = strings.ReplaceAll(line[at:span[0]], "%%", "%")
		brightLiteral(b, before, base, accent, true)
		text := fmt.Sprintf(verb, args[0])
		if color := brightArg(args[0], before, literal, base, accent, prompt); prompt && color == base {
			brightLiteral(b, text, base, true, false) // a prompt passed as text
		} else {
			b.WriteString(colored(color, text))
		}
		args, at = args[1:], span[1]
	}
	brightLiteral(b, strings.ReplaceAll(line[at:], "%%", "%"), base, accent, false)
}

func brightArg(arg any, before, literal, base string, accent, prompt bool) string {
	if _, failed := arg.(error); failed {
		return brightWarn
	}
	text, isText := arg.(string)
	switch {
	case strings.HasSuffix(before, "Selling: "), strings.HasSuffix(before, "Warps lead to: "), strings.HasSuffix(before, "Warps: "), text == "Selling":
		return brightChoice
	case text == "Buying":
		return brightGood
	case !isText, leadingNum.MatchString(text), !accent:
		return brightValue
	case prompt:
		return base
	case strings.HasSuffix(before, "Planet: "):
		return brightGood
	case strings.TrimSpace(literal) == "":
		return brightValue // a message body on a line of its own
	}
	return brightName
}

// The drawn DOS screens carry their own colors. These give the same cells the
// bright ones; row 25, the local status line, keeps its bar.

func brightTitle(cells []byte) {
	for i := 1; i < 24*160; i += 2 {
		cells[i] |= 8
	}
}

func brightInfo(cells []byte) {
	for row := 0; row < 24; row++ {
		attr := byte(3)
		for x := 0; x < 80; x++ {
			i := (row*80 + x) * 2
			if cells[i] >= 0xb3 { // box drawing starts a new column
				attr = 3
			}
			cells[i+1] = attr
			if cells[i] == '[' {
				attr = 11
				cells[i+1] = attr
			} else if cells[i] == ':' {
				attr = 15
			}
		}
	}
}

func brightHelp(cells []byte) {
	for row := 0; row < 24; row++ {
		text := make([]byte, 80)
		for x := range text {
			text[x] = cells[(row*80+x)*2]
		}
		paint := func(from, to int, attr byte) {
			for x := from; x < to; x++ {
				cells[(row*80+x)*2+1] = attr
			}
		}
		paint(0, 80, 7)
		if headingLine.Match(text) {
			paint(0, 80, 11)
			continue
		}
		for _, key := range helpKey.FindAllSubmatchIndex(text, -1) {
			paint(key[2], key[3], 14)
		}
	}
}

func brightLiteral(b *strings.Builder, text, base string, accent, label bool) {
	if !accent {
		b.WriteString(colored(base, text))
		return
	}
	at := 0
	for _, m := range brightToken.FindAllStringSubmatchIndex(text, -1) {
		b.WriteString(colored(base, text[at:m[0]]))
		color := brightLabel
		if base == brightName && strings.TrimSpace(text[m[1]:]) == "" && m[6] >= 0 && !label {
			color = base // the colon ending a question, not a label
		} else if m[2] >= 0 {
			color = brightChoice
		} else if m[4] >= 0 {
			color = brightValue
		}
		b.WriteString(colored(color, text[m[0]:m[1]]))
		at = m[1]
	}
	b.WriteString(colored(base, text[at:]))
}

// colored leaves blank text alone; there is nothing to see in any color.
func colored(color, text string) string {
	if strings.TrimSpace(text) == "" {
		return text
	}
	return "\x1b[0;" + color + "m" + text
}
