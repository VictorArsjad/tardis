package app_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/VictorArsjad/tardis/internal/executor"
	"github.com/VictorArsjad/tardis/internal/testkit"
)

// typeLine presses the keys of line at the `:` prompt, without Enter.
// hintOf is the prompt line with the padding an overlay gives every screen line.
func hintOf(m tea.Model) string {
	h, _ := bars(m)
	return strings.TrimRight(h, " ")
}

func typeLine(t *testing.T, m tea.Model, line string) tea.Model {
	t.Helper()
	keys := []string{":"}
	for _, r := range line {
		keys = append(keys, string(r))
	}
	return press(t, m, keys...)
}

// rawRun types line at the prompt and presses Enter.
func rawRun(t *testing.T, m tea.Model, line string) tea.Model {
	t.Helper()
	return press(t, typeLine(t, m, line), "enter")
}

// sentRaw are the displays of the non-auto commands sent after the first n records.
func sentRaw(f *executor.Fake, n int) []string {
	var out []string
	for _, r := range f.Records()[n:] {
		if r.Sent() && !r.Auto {
			out = append(out, r.Display())
		}
	}
	return out
}

func TestRAW1_RawCommandReplyShowsInTheRawPane(t *testing.T) {
	m, f := startKeys(t, &db{Names: numbered(3)})
	f.Script("TTL", executor.Reply{Value: int64(5)}, time.Millisecond)
	n := len(f.Records())
	m = rawRun(t, m, "TTL key:00001")
	out := screen(m)
	for _, want := range []string{"┌─ raw command", ": TTL key:00001", "(integer) 5", "Esc close"} {
		if !strings.Contains(out, want) {
			t.Errorf("screen lacks %q:\n%s", want, out)
		}
	}
	if got := sentRaw(f, n); len(got) != 1 || got[0] != "TTL key:00001" {
		t.Errorf("sent = %v", got)
	}
}

func TestRAW4_InternalCommandsAreNotRawCommands(t *testing.T) {
	m, f := startKeys(t, &db{Names: numbered(3)})
	selectOK(f)
	n := len(f.Records())
	m = rawRun(t, m, "db 2")
	if strings.Contains(screen(m), "raw command") {
		t.Errorf(":db opened the raw pane:\n%s", screen(m))
	}
	if got := sentRaw(f, n); len(got) != 1 || got[0] != "SELECT 2" {
		t.Errorf("sent = %v", got)
	}
}

func TestRAW4_QuotedArgumentsAreTokenisedLikeRedisCLI(t *testing.T) {
	m, f := startKeys(t, &db{Names: numbered(1)})
	f.Script("ECHO", executor.Reply{Value: "x"}, 0)
	n := len(f.Records())
	m = rawRun(t, m, `ECHO "a b\x41"`)
	if got := userSent(f, n); len(got) != 1 || got[0] != "ECHO a bA" {
		t.Errorf("sent = %v", got)
	}
	_ = m
}

func TestRAW3_PaneRendersNestedArraysAndNil(t *testing.T) {
	m, f := startKeys(t, &db{Names: numbered(1)})
	f.Script("SCAN", executor.Reply{Value: []any{"Ana", nil, []any{int64(1), "x\ny"}, []any{}}}, 0)
	m = rawRun(t, m, "SCAN 0 COUNT 10")
	out := screen(m)
	for _, want := range []string{`1) "Ana"`, `2) (nil)`, `3) 1) (integer) 1`, `   2) "x\ny"`, `4) (empty array)`} {
		if !strings.Contains(out, want) {
			t.Errorf("screen lacks %q:\n%s", want, out)
		}
	}
}

func TestRAW3_PaneShowsAnErrorReply(t *testing.T) {
	m, f := startKeys(t, &db{Names: numbered(1)})
	f.Script("TYPE", executor.Reply{Err: errors.New("ERR wrong number of arguments for 'type' command")}, 0)
	m = rawRun(t, m, "TYPE")
	if out := screen(m); !strings.Contains(out, "(error) ERR wrong number of arguments for 'type' command") {
		t.Errorf("screen:\n%s", out)
	}
	if _, bar := bars(m); !strings.Contains(bar, "TYPE") || !strings.Contains(bar, "✗ ERR wrong number") {
		t.Errorf("command bar = %q", bar)
	}
}

func TestRAW3_RepliesOverAThousandItemsAreTruncatedWithANote(t *testing.T) {
	m, f := startKeys(t, &db{Names: numbered(1)})
	var big []any
	for i := 0; i < 1500; i++ {
		big = append(big, int64(i))
	}
	f.Script("SSCAN", executor.Reply{Value: big}, 0)
	m = rawRun(t, m, "SSCAN s 0")
	m = press(t, m, "G")
	out := screen(m)
	if !strings.Contains(out, "truncated at 1,000 items") || !strings.Contains(out, "(integer) 999") || strings.Contains(out, "(integer) 1000") {
		t.Errorf("screen:\n%s", out)
	}
}

// Over RESP2 (the connection protocol) INFO is one bulk string: the pane
// draws its lines as text, as redis-cli does, not one quoted line.
func TestRAW3_InfoReplyIsDrawnAsLines(t *testing.T) {
	m, f := startKeys(t, &db{Names: numbered(1)})
	f.Script("INFO", executor.Reply{Value: "# Server\r\nredis_version:7.4.1\r\n\r\n# Clients\r\nconnected_clients:1\r\n"}, 0)
	m = rawRun(t, m, "INFO")
	out := screen(m)
	for _, want := range []string{"│ # Server", "│ redis_version:7.4.1", "│ connected_clients:1"} {
		if !strings.Contains(out, want) {
			t.Errorf("screen lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, `\r\n`) {
		t.Errorf("INFO drawn as one quoted line:\n%s", out)
	}
}

// Over RESP2 COMMAND DOCS is a flat list: name, docs, name, docs.
func TestRAW2_TabCompletesFromARESP2FlatCommandDocs(t *testing.T) {
	m, f := startKeys(t, &db{Names: numbered(1)})
	f.Script("COMMAND", executor.Reply{Value: []any{"hello-cmd", []any{"summary", "x", "group", "y"}, "get", []any{"summary", "z"}}}, 0)
	m = press(t, m, ":", "z", "tab", "esc", ":", "h", "e", "l", "tab")
	if hint := hintOf(m); hint != " :HELLO-CMD█" {
		t.Errorf("completion = %q", hint)
	}
}

func TestCMD1_BarShowsTheRawCommandsResult(t *testing.T) {
	m, f := startKeys(t, &db{Names: numbered(1)})
	f.Script("LLEN", executor.Reply{Value: int64(7)}, 1200*time.Microsecond)
	m = rawRun(t, m, "LLEN q")
	if _, bar := bars(m); strings.TrimSpace(bar) != "LLEN q   ✓ 1 item  1.2ms" {
		t.Errorf("command bar = %q", bar)
	}
	// A raw command is the user's, not an auto command.
	for _, r := range f.Records() {
		if r.Display() == "LLEN q" && r.Auto {
			t.Errorf("raw command recorded as auto")
		}
	}
}

func TestRAW5_RefusedCommandSendsNothingAndShowsWhy(t *testing.T) {
	m, f := startKeys(t, &db{Names: numbered(1)})
	n := len(f.Records())
	lines := []string{"KEYS *", "FLUSHDB", "CONFIG SET maxmemory 1", "BLPOP l 0"}
	for _, line := range lines[:1] {
		m = rawRun(t, m, line)
		out := screen(m)
		flat := strings.Join(strings.Fields(strings.NewReplacer("│", " ", "┌", " ", "┐", " ").Replace(out)), " ")
		if !strings.Contains(out, ": "+line) || !strings.Contains(flat, "✗ KEYS scans the whole keyspace") {
			t.Errorf("%s: screen:\n%s", line, out)
		}
		if _, bar := bars(m); !strings.Contains(bar, line) || !strings.Contains(bar, "✗ refused: KEYS scans") {
			t.Errorf("%s: command bar = %q", line, bar)
		}
	}
	for _, line := range []string{"CONFIG SET maxmemory 1", "BLPOP l 0"} {
		m = rawRun(t, m, line)
		if out := screen(m); !strings.Contains(out, ": "+line) || !strings.Contains(out, "not available in tardis v1") {
			t.Errorf("%s: screen:\n%s", line, out)
		}
	}
	if got := sentRaw(f, n); len(got) != 0 {
		t.Errorf("refused commands were sent: %v", got)
	}
	var refused int
	for _, r := range f.Records()[n:] {
		if r.Refused() {
			refused++
		}
	}
	if refused != 3 {
		t.Errorf("%d refused records, want 3", refused)
	}
}

func TestRAW5_RefusedSecretsAreRedactedInThePaneTheBarAndTheLog(t *testing.T) {
	m, _ := startKeys(t, &db{Names: numbered(1)})
	m = rawRun(t, m, "AUTH hunter2")
	m = rawRun(t, m, "CONFIG SET requirepass s3cret")
	out := screen(m)
	if strings.Contains(out, "hunter2") || strings.Contains(out, "s3cret") {
		t.Errorf("a secret is on the screen:\n%s", out)
	}
	if !strings.Contains(out, ": AUTH ***") || !strings.Contains(out, "requirepass ***") {
		t.Errorf("echo is not redacted:\n%s", out)
	}
	m = press(t, m, "esc", "L")
	out = screen(m)
	if strings.Contains(out, "hunter2") || strings.Contains(out, "s3cret") || !strings.Contains(out, "AUTH ***") {
		t.Errorf("log:\n%s", out)
	}
}

func TestRAW4_UnbalancedQuoteIsAnErrorFlashAndSendsNothing(t *testing.T) {
	m, f := startKeys(t, &db{Names: numbered(1)})
	n := len(f.Records())
	m = rawRun(t, m, `GET "abc`)
	out := screen(m)
	if !strings.Contains(out, "unbalanced quotes") || strings.Contains(out, "raw command") {
		t.Errorf("screen:\n%s", out)
	}
	if len(f.Records()) != n {
		t.Errorf("a record was made: %v", f.Records()[n:])
	}
}

func TestRAW1_EscClosesThePane(t *testing.T) {
	m, f := startKeys(t, &db{Names: numbered(3)})
	f.Script("PING", executor.Reply{Value: "PONG"}, 0)
	m = rawRun(t, m, "PING")
	m = press(t, m, "esc")
	if strings.Contains(screen(m), "raw command") {
		t.Errorf("pane still open:\n%s", screen(m))
	}
	m = press(t, m, "j") // the keys list has its keys back
	sel := ""
	for _, l := range strings.Split(rawScreen(m), "\n") {
		if reverseOn.MatchString(l) {
			sel = l
		}
	}
	if !strings.Contains(sel, "key:00001") {
		t.Errorf("j should select the second key: %q", sel)
	}
}

func TestRAW1_ColonInThePaneOpensThePromptAndThePaneStays(t *testing.T) {
	m, f := startKeys(t, &db{Names: numbered(3)})
	f.Script("PING", executor.Reply{Value: "PONG"}, 0)
	f.Script("TTL", executor.Reply{Value: int64(-1)}, 0)
	m = rawRun(t, m, "PING")
	m = typeLine(t, m, "TTL k")
	if hint := hintOf(m); hint != " :TTL k█" {
		t.Errorf("prompt line = %q", hint)
	}
	if !strings.Contains(screen(m), "raw command") {
		t.Errorf("pane closed while typing:\n%s", screen(m))
	}
	m = press(t, m, "enter")
	out := screen(m)
	if !strings.Contains(out, ": PING") || !strings.Contains(out, ": TTL k") || !strings.Contains(out, `"PONG"`) || !strings.Contains(out, "(integer) -1") {
		t.Errorf("both exchanges should show:\n%s", out)
	}
	// Focus is back on the pane: Esc closes it, it does not reach the keys list.
	m = press(t, m, "esc")
	if strings.Contains(screen(m), "raw command") {
		t.Errorf("Esc did not close the pane")
	}
}

func TestRAW1_EscInThePromptKeepsThePane(t *testing.T) {
	m, f := startKeys(t, &db{Names: numbered(3)})
	f.Script("PING", executor.Reply{Value: "PONG"}, 0)
	m = rawRun(t, m, "PING")
	m = press(t, typeLine(t, m, "xx"), "esc")
	if hint := hintOf(m); strings.Contains(hint, "█") {
		t.Errorf("prompt still open: %q", hint)
	}
	if !strings.Contains(screen(m), "raw command") {
		t.Errorf("Esc in the prompt closed the pane")
	}
}

func TestRAW1_PaneScrolls(t *testing.T) {
	m, f := startKeys(t, &db{Names: numbered(1)})
	var long []any
	for i := 0; i < 100; i++ {
		long = append(long, fmt.Sprintf("item%03d", i))
	}
	f.Script("SSCAN", executor.Reply{Value: long}, 0)
	m = rawRun(t, m, "SSCAN s 0")
	out := screen(m)
	if !strings.Contains(out, ": SSCAN s 0") || !strings.Contains(out, "item000") || strings.Contains(out, "item099") {
		t.Fatalf("a long reply starts at its top:\n%s", out)
	}
	m = press(t, m, "G")
	if out = screen(m); !strings.Contains(out, "item099") || strings.Contains(out, "item000") {
		t.Errorf("G:\n%s", out)
	}
	m = press(t, m, "g")
	if out = screen(m); !strings.Contains(out, "item000") {
		t.Errorf("g:\n%s", out)
	}
	m = press(t, m, "j", "j")
	if out = screen(m); strings.Contains(out, ": SSCAN s 0") {
		t.Errorf("j j should scroll the echo away:\n%s", out)
	}
	m = press(t, m, "k", "k")
	if out = screen(m); !strings.Contains(out, ": SSCAN s 0") {
		t.Errorf("k k:\n%s", out)
	}
}

func TestRAW1_PaneKeepsAtMost200Exchanges(t *testing.T) {
	m, f := startKeys(t, &db{Names: numbered(1)})
	f.Script("ECHO", executor.Reply{Value: "x"}, 0)
	for i := 0; i < 230; i++ {
		m = rawRun(t, m, fmt.Sprintf("ECHO n%d", i))
	}
	m = press(t, m, "g")
	out := screen(m)
	if strings.Contains(out, ": ECHO n29\n") || strings.Contains(out, ": ECHO n29 ") {
		t.Errorf("the oldest exchanges should be dropped:\n%s", out)
	}
	if !strings.Contains(out, ": ECHO n30") {
		t.Errorf("exchange 31 is the oldest kept:\n%s", out)
	}
}

func TestRAW2_HistoryDoesNotKeepACommandThatCarriesACredential(t *testing.T) {
	m, f := startKeys(t, &db{Names: numbered(1)})
	f.Script("PING", executor.Reply{Value: "PONG"}, 0)
	m = rawRun(t, m, "PING")
	m = rawRun(t, m, "AUTH x")
	m = rawRun(t, m, "CONFIG SET requirepass s3cret")
	m = press(t, m, "esc", ":", "up")
	if hint := hintOf(m); hint != " :PING█" {
		t.Errorf("↑ should reach the last command without a credential: %q", hint)
	}
	m = press(t, m, "up")
	if hint := hintOf(m); hint != " :PING█" {
		t.Errorf("nothing else is in the history: %q", hint)
	}
}

func TestRAW2_HistoryRecallsRawCommands(t *testing.T) {
	m, f := startKeys(t, &db{Names: numbered(1)})
	f.Script("PING", executor.Reply{Value: "PONG"}, 0)
	m = rawRun(t, m, "PING")
	m = press(t, m, ":", "up")
	if hint := hintOf(m); hint != " :PING█" {
		t.Errorf("prompt line = %q", hint)
	}
}

// scriptDocs scripts COMMAND DOCS as RESP3 returns it (a map keyed by name).
func scriptDocs(f *executor.Fake, names ...string) {
	f.Script("COMMAND", executor.Reply{Value: docs(names...)}, 0)
}

func docs(names ...string) map[any]any {
	m := map[any]any{}
	for _, n := range names {
		m[n] = map[any]any{"summary": "x"}
	}
	return m
}

func countDocs(f *executor.Fake) int {
	n := 0
	for _, r := range f.Records() {
		if r.Display() == "COMMAND DOCS" {
			n++
			if !r.Auto {
				panic("COMMAND DOCS must be an auto command")
			}
		}
	}
	return n
}

func TestRAW2_TabCompletesFromCommandDocsFetchedOnceOnTheFirstTab(t *testing.T) {
	m, f := startKeys(t, &db{Names: numbered(1)})
	scriptDocs(f, "zrevrangebylex", "zrank", "get", "hello-cmd")
	if countDocs(f) != 0 {
		t.Fatalf("COMMAND DOCS sent before any Tab")
	}
	m = press(t, m, ":", "z", "r", "e", "tab")
	if countDocs(f) != 1 {
		t.Errorf("COMMAND DOCS sent %d times after the first Tab", countDocs(f))
	}
	// Names from the server arrive after the first Tab: the next run completes with them.
	m = press(t, m, "esc", ":", "h", "e", "l", "tab")
	if hint := hintOf(m); hint != " :HELLO-CMD█" {
		t.Errorf("a name only COMMAND DOCS knows: %q", hint)
	}
	m = press(t, m, "ctrl+u", "z", "r", "tab")
	if hint := hintOf(m); hint != " :ZRANK█" && hint != " :ZREVRANGEBYLEX█" {
		t.Errorf("completion = %q", hint)
	}
	if countDocs(f) != 1 {
		t.Errorf("COMMAND DOCS sent %d times, want once per session", countDocs(f))
	}
}

func TestRAW2_TabCompletesToUppercaseAnyCase(t *testing.T) {
	m, f := startKeys(t, &db{Names: numbered(1)})
	scriptDocs(f, "hgetall", "hget")
	m = press(t, m, ":", "h", "g", "e", "tab")
	if hint := hintOf(m); hint != " :HGET█" && hint != " :HGETALL█" {
		t.Errorf("completion = %q", hint)
	}
	m = press(t, m, "ctrl+u", "H", "G", "E", "T", "A", "tab")
	if hint := hintOf(m); hint != " :HGETALL█" {
		t.Errorf("completion = %q", hint)
	}
}

func TestRAW2_TabFallsBackToTheBuiltInListWhenCommandDocsFails(t *testing.T) {
	m, f := startKeys(t, &db{Names: numbered(1)})
	f.Script("COMMAND", executor.Reply{Err: errors.New("ERR unknown command 'DOCS', with args beginning with: ")}, 0)
	m = press(t, m, ":", "s", "m", "e", "tab") // the first Tab completes at once, from the built-in list
	if hint := hintOf(m); hint != " :SMEMBERS█" && hint != " :SMISMEMBER█" && hint != " :SMOVE█" {
		t.Errorf("built-in completion = %q", hint)
	}
	m = press(t, m, "ctrl+u", "h", "g", "e", "t", "a", "tab")
	if hint := hintOf(m); hint != " :HGETALL█" {
		t.Errorf("after the failure: %q", hint)
	}
	press(t, m, "esc", ":", "z", "tab")
	if countDocs(f) != 1 {
		t.Errorf("a failed COMMAND DOCS is not retried: %d", countDocs(f))
	}
}

func TestRAW2_DBKeepsItsOwnCompletion(t *testing.T) {
	m, f := startKeys(t, &db{Names: numbered(1)})
	scriptDocs(f, "dbsize", "debug")
	m = press(t, m, ":", "d", "b", " ", "tab")
	if hint := hintOf(m); !strings.HasPrefix(hint, " :db ") {
		t.Errorf("hint = %q", hint)
	}
	if countDocs(f) != 0 {
		t.Errorf("Tab after `db ` fetched COMMAND DOCS")
	}
}

func TestNFR10_ForbiddenCommandsTypedAtThePromptNeverReachRedis(t *testing.T) {
	m, f := startKeys(t, &db{Names: numbered(1)})
	for _, line := range []string{"KEYS *", "keys user:*", "DEL k", "FLUSHDB", "FLUSHALL", "CONFIG SET maxmemory 1", "MONITOR", "SHUTDOWN"} {
		m = rawRun(t, m, line)
	}
	if got := executor.ForbiddenIn(f.Records()); len(got) != 0 {
		t.Errorf("forbidden commands sent: %v", got)
	}
}

func TestGolden_RawPane(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	for _, size := range [][2]int{{80, 24}, {120, 40}} {
		t.Run(fmt.Sprintf("%dx%d", size[0], size[1]), func(t *testing.T) {
			m, f := startKeys(t, &db{Names: []string{"session:1042", "user:1042"}})
			f.Script("SCAN", executor.Reply{Value: []any{"Ana Lopez", nil, []any{int64(1), "ana@example.com"}, []any{}}}, 1100*time.Microsecond)
			m, _ = run(t, m, tea.WindowSizeMsg{Width: size[0], Height: size[1]})
			m = rawRun(t, m, "SCAN 0 MATCH user:* COUNT 200")
			m = rawRun(t, m, "KEYS user:*")
			testkit.Golden(t, fmt.Sprintf("testdata/raw_%dx%d.golden", size[0], size[1]), screen(m)+"\n")
		})
	}
}
