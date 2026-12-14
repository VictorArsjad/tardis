// Package theme is the one place that decides how tardis looks on a limited
// terminal (NFR-5, NFR-16). main reads the environment once (Detect) and hands
// the Theme down; no view calls os.Getenv.
//
//   - Colours and text styles live in Styles, built from the Theme. Without
//     colour a style keeps only attributes (bold, reverse, underline), so a
//     selection stays visible (AC-20).
//   - Finish is the last step of drawing a screen. It strips any colour that a
//     style outside this package still sets (no colour codes at all, so a
//     later ticket cannot break NO_COLOR by accident) and, in ASCII mode, maps
//     the box-drawing and symbol runes to ASCII stand-ins of the same width,
//     so no column moves.
//   - Text is for free text whose glyphs may change width in ASCII mode
//     (✓ → ok): flashes, the command bar and the log.
//
// One ellipsis story: in ASCII mode the ellipsis is "~" everywhere. "..." would
// be three cells wide and every truncation (Fit, TopBorder, JoinBlocks) cuts to
// a width in cells, so a wider tail would move columns.
//
// Import graph: theme is a leaf (it imports lipgloss only).
package theme

import (
	"regexp"
	"strconv"
	"strings"

	"charm.land/lipgloss/v2"
)

// Theme is what the terminal can show. The zero value is the full look.
type Theme struct {
	NoColor bool // no colour codes at all; selections use reverse video
	ASCII   bool // ASCII borders and glyphs
}

// Detect decides the theme from the environment, once. The rules:
//
//   - NO_COLOR set and not empty (no-color.org): no colour.
//   - TERM=dumb: no colour and ASCII.
//   - TERM unset or empty: the terminal is unknown, so no colour, but Unicode:
//     an unknown terminal is not a reason to fear UTF-8 (kubectl exec usually
//     sets TERM, and a pty that handles our bytes handles UTF-8 too).
//   - ASCII also for an explicit locale that is not UTF-8: the first set one
//     of LC_ALL, LC_CTYPE, LANG ("C", "POSIX", "…ISO-8859-1").
//   - No locale variable at all is NOT a reason for ASCII: pods often have no
//     LANG and kubectl exec handles UTF-8. (internal/version is stricter, on
//     purpose, for the --version logo.)
func Detect(env map[string]string) Theme {
	var t Theme
	term := env["TERM"]
	if env["NO_COLOR"] != "" || term == "" || term == "dumb" {
		t.NoColor = true
	}
	if term == "dumb" {
		t.ASCII = true
	}
	for _, k := range []string{"LC_ALL", "LC_CTYPE", "LANG"} {
		if v := strings.ToLower(env[k]); v != "" {
			if !strings.Contains(v, "utf-8") && !strings.Contains(v, "utf8") {
				t.ASCII = true
			}
			break
		}
	}
	return t
}

// Styles are every colour and text style of the screens.
type Styles struct {
	Header, Hint, Cmd, Border, Stale lipgloss.Style
	TableHead, Bold, Fail            lipgloss.Style
	// Sel is the selected row of the pane that has the focus; DimSel the one
	// of a pane that has not. Without colour Sel is reverse video and DimSel
	// underlined: the focused one is the one that stands out (AC-20).
	Sel, DimSel                      lipgloss.Style
	FlashInfo, FlashWarn, FlashError lipgloss.Style
}

// Styles builds the styles of t.
func (t Theme) Styles() Styles {
	fg := func(code string) lipgloss.Style {
		s := lipgloss.NewStyle()
		if !t.NoColor {
			s = s.Foreground(lipgloss.Color(code))
		}
		return s
	}
	s := Styles{
		Header:     fg("39").Bold(true),
		Hint:       fg("241"),
		Cmd:        fg("214"),
		Border:     fg("240"),
		Stale:      fg("11"),
		TableHead:  fg("241").Bold(true),
		Bold:       lipgloss.NewStyle().Bold(true),
		Fail:       fg("203"),
		Sel:        lipgloss.NewStyle().Reverse(true),
		DimSel:     lipgloss.NewStyle().Reverse(true).Faint(true),
		FlashInfo:  fg("42"),
		FlashWarn:  fg("11"),
		FlashError: fg("9").Bold(true),
	}
	if t.NoColor {
		s.DimSel = lipgloss.NewStyle().Underline(true) // faint is not reliable; it must differ from Sel
		s.Stale = s.Stale.Bold(true)
	}
	return s
}

// Finish is the final pass over a drawn screen (see the package comment).
//
// In ASCII mode it rewrites box, ellipsis and arrow glyphs wherever they are on
// the screen, inside data (a key called "a→b") as much as in the chrome. That
// is a deliberate trade-off: a terminal that cannot show UTF-8 would show
// garbage for them anyway, and a screen-wide pass cannot miss a glyph a later
// ticket adds. (Follow-up: theme.Glyphs at the source; see ticket 23.)
func (t Theme) Finish(screen string) string {
	if t.NoColor {
		screen = stripColour(screen)
	}
	if t.ASCII {
		screen = strings.Map(func(r rune) rune {
			if r >= 0x2400 && r <= 0x2421 { // the control pictures the editor draws (␉, ␡ ...): one cell, kept as ^
				return '^'
			}
			return r
		}, asciiRunes.Replace(screen))
	}
	return screen
}

// asciiRunes maps each rune to one ASCII rune: widths are kept.
var asciiRunes = strings.NewReplacer(
	"─", "-", "│", "|", "━", "-", "┃", "|", "═", "-", "║", "|",
	"╭", "+", "╮", "+", "╰", "+", "╯", "+", "┌", "+", "┐", "+", "└", "+", "┘", "+",
	"┬", "+", "┴", "+", "├", "+", "┤", "+", "┼", "+",
	"…", "~", "·", "-", "–", "-", "›", ">", "→", ">", "↵", "$", "█", "_", "▌", "|", "▲", "^", "▼", "v", "●", "*",
	"✓", "+", "✗", "x", "⚠", "!", "ℹ", "i",
)

// asciiText maps the glyphs that may be wider in ASCII.
var asciiText = strings.NewReplacer("✓", "ok", "✗", "ERR", "⚠", "!", "ℹ", "i", "…", "~", "·", "-", "→", "->", "↵", "$")

// Text is s with its symbols spelled out in ASCII mode (✓ → ok, … → ...). It
// changes widths, so call it on text before it is measured or fitted.
func (t Theme) Text(s string) string {
	if !t.ASCII {
		return s
	}
	return asciiText.Replace(s)
}

var sgr = regexp.MustCompile(`\x1b\[([0-9;:]*)m`)

// stripColour removes the colour parameters from every SGR sequence and keeps
// the others (bold, faint, underline, reverse, reset).
func stripColour(s string) string {
	if !strings.Contains(s, "\x1b[") {
		return s
	}
	return sgr.ReplaceAllStringFunc(s, func(seq string) string {
		params := seq[2 : len(seq)-1]
		if params == "" {
			return seq
		}
		var keep []string
		parts := strings.Split(params, ";")
		for i := 0; i < len(parts); i++ {
			p := parts[i]
			head := p
			if j := strings.IndexByte(p, ':'); j >= 0 {
				head = p[:j]
			}
			n, err := strconv.Atoi(head)
			switch {
			case err != nil:
				keep = append(keep, p)
			case n == 38 || n == 48 || n == 58:
				if strings.Contains(p, ":") { // colon form carries its own arguments
					continue
				}
				if i+1 < len(parts) && parts[i+1] == "5" {
					i += 2
				} else if i+1 < len(parts) && parts[i+1] == "2" {
					i += 4
				}
			case n == 39 || n == 49 || n == 59 || (n >= 30 && n <= 37) || (n >= 40 && n <= 47) || (n >= 90 && n <= 97) || (n >= 100 && n <= 107):
			default:
				keep = append(keep, p)
			}
		}
		if len(keep) == 0 {
			return ""
		}
		return "\x1b[" + strings.Join(keep, ";") + "m"
	})
}
