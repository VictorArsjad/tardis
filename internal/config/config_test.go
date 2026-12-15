package config_test

import (
	"reflect"
	"strings"
	"testing"

	"github.com/VictorArsjad/tardis/internal/config"
	_ "github.com/VictorArsjad/tardis/internal/testkit"
)

func TestCONN4_DefaultsWithNoArgsOrEnv(t *testing.T) {
	cfg, warns, err := config.Resolve(nil, nil)
	if err != nil || len(warns) != 0 {
		t.Fatalf("err=%v warns=%v", err, warns)
	}
	want := config.Config{Host: "127.0.0.1", Port: 6379}
	if cfg != want {
		t.Errorf("got %+v, want %+v", cfg, want)
	}
}

// MIN-7, CONN-10: --minimal starts in minimal mode.
func TestMIN7_MinimalFlag(t *testing.T) {
	cfg, _, err := config.Resolve([]string{"--minimal"}, nil)
	if err != nil || !cfg.Minimal {
		t.Errorf("--minimal: %+v %v", cfg, err)
	}
	cfg, _, err = config.Resolve(nil, nil)
	if err != nil || cfg.Minimal {
		t.Errorf("no flag: %+v %v", cfg, err)
	}
	if !strings.Contains(config.Usage, "--minimal") {
		t.Errorf("usage does not mention --minimal:\n%s", config.Usage)
	}
}

func TestCONN2_FlagsAreParsed(t *testing.T) {
	cfg, _, err := config.Resolve([]string{
		"-h", "redis.example", "-p", "6380", "-a", "pw", "--user", "u", "-n", "2",
		"--tls", "--cacert", "/ca.pem", "--insecure", "--readonly",
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	want := config.Config{
		Host: "redis.example", Port: 6380, User: "u", Password: "pw", DB: 2,
		TLS: true, CACert: "/ca.pem", Insecure: true, ReadOnly: true,
	}
	if !reflect.DeepEqual(cfg, want) {
		t.Errorf("got %+v, want %+v", cfg, want)
	}
}

func TestCONN2_VersionAndHelpFlags(t *testing.T) {
	cfg, _, err := config.Resolve([]string{"--version"}, nil)
	if err != nil || !cfg.Version {
		t.Errorf("--version: %+v %v", cfg, err)
	}
	cfg, _, err = config.Resolve([]string{"--help"}, nil)
	if err != nil || !cfg.Help {
		t.Errorf("--help: %+v %v", cfg, err)
	}
	// redis-cli's -h is the host, never help.
	cfg, _, err = config.Resolve([]string{"-h", "box"}, nil)
	if err != nil || cfg.Help || cfg.Host != "box" {
		t.Errorf("-h: %+v %v", cfg, err)
	}
}

func TestCONN3_CONN4_PrecedenceAndURLs(t *testing.T) {
	tests := []struct {
		name string
		args []string
		env  map[string]string
		want config.Config
	}{
		{"url", []string{"redis://u:pw@h1:7000/3"}, nil,
			config.Config{Host: "h1", Port: 7000, User: "u", Password: "pw", DB: 3}},
		{"rediss implies tls", []string{"rediss://h1:6380"}, nil,
			config.Config{Host: "h1", Port: 6380, TLS: true}},
		{"url without port or db", []string{"redis://h1"}, nil,
			config.Config{Host: "h1", Port: 6379}},
		{"password only url", []string{"redis://:pw@h1"}, nil,
			config.Config{Host: "h1", Port: 6379, Password: "pw"}},
		{"percent-encoded password", []string{"redis://u:p%40ss%2Fw@h1"}, nil,
			config.Config{Host: "h1", Port: 6379, User: "u", Password: "p@ss/w"}},
		{"ipv6 host", []string{"redis://[::1]:6380"}, nil,
			config.Config{Host: "::1", Port: 6380}},
		{"REDIS_URL used when no url arg", nil, map[string]string{"REDIS_URL": "rediss://u:pw@e:6381/1"},
			config.Config{Host: "e", Port: 6381, User: "u", Password: "pw", DB: 1, TLS: true}},
		{"positional url beats REDIS_URL entirely", []string{"redis://a:1"},
			map[string]string{"REDIS_URL": "rediss://u:pw@e:6381/1"},
			config.Config{Host: "a", Port: 1}},
		{"flags beat url", []string{"redis://u:pw@h1:7000/3", "-h", "fh", "-p", "1", "--user", "fu", "-a", "fpw", "-n", "9"}, nil,
			config.Config{Host: "fh", Port: 1, User: "fu", Password: "fpw", DB: 9}},
		{"flags beat REDIS_URL, rest kept", []string{"-n", "2"}, map[string]string{"REDIS_URL": "redis://u:pw@e:6381/1"},
			config.Config{Host: "e", Port: 6381, User: "u", Password: "pw", DB: 2}},
		{"flags may follow the url", []string{"redis://h1", "--tls"}, nil,
			config.Config{Host: "h1", Port: 6379, TLS: true}},
		{"explicit -n 0 beats url db", []string{"redis://h1/3", "-n", "0"}, nil,
			config.Config{Host: "h1", Port: 6379}},
		{"REDISCLI_AUTH fills missing password", nil, map[string]string{"REDISCLI_AUTH": "envpw"},
			config.Config{Host: "127.0.0.1", Port: 6379, Password: "envpw"}},
		{"REDISCLI_AUTH loses to url password", []string{"redis://:urlpw@h"}, map[string]string{"REDISCLI_AUTH": "envpw"},
			config.Config{Host: "h", Port: 6379, Password: "urlpw"}},
		{"REDISCLI_AUTH loses to -a", []string{"-a", "flagpw"}, map[string]string{"REDISCLI_AUTH": "envpw"},
			config.Config{Host: "127.0.0.1", Port: 6379, Password: "flagpw"}},
		{"empty env values are unset", nil, map[string]string{"REDIS_URL": "", "REDISCLI_AUTH": ""},
			config.Config{Host: "127.0.0.1", Port: 6379}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg, _, err := config.Resolve(tt.args, tt.env)
			if err != nil {
				t.Fatal(err)
			}
			if cfg != tt.want {
				t.Errorf("got  %+v\nwant %+v", cfg, tt.want)
			}
		})
	}
}

func TestCONN11_PasswordFlagWarnsOnStderr(t *testing.T) {
	_, warns, err := config.Resolve([]string{"-a", "s3cret"}, nil)
	if err != nil || len(warns) != 1 {
		t.Fatalf("err=%v warns=%v", err, warns)
	}
	if !strings.Contains(warns[0], "-a") || !strings.Contains(warns[0], "process list") || !strings.Contains(warns[0], "REDISCLI_AUTH") {
		t.Errorf("warning = %q", warns[0])
	}
	if strings.Contains(warns[0], "s3cret") {
		t.Errorf("warning leaks the password: %q", warns[0])
	}
	// No warning for the safe routes.
	_, warns, _ = config.Resolve(nil, map[string]string{"REDISCLI_AUTH": "s3cret"})
	if len(warns) != 0 {
		t.Errorf("REDISCLI_AUTH warned: %v", warns)
	}
}

func TestCONN_BadInputIsAnErrorThatNeverLeaksThePassword(t *testing.T) {
	tests := []struct {
		name string
		args []string
		env  map[string]string
		want string
	}{
		{"unknown flag", []string{"--nope"}, nil, "unknown flag --nope"},
		{"missing value", []string{"-p"}, nil, "-p needs a value"},
		{"port not a number", []string{"-p", "abc"}, nil, "invalid port"},
		{"port too big", []string{"-p", "70000"}, nil, "invalid port"},
		{"negative db", []string{"-n", "-1"}, nil, "invalid database"},
		{"db not a number", []string{"-n", "x"}, nil, "invalid database"},
		{"two urls", []string{"redis://a", "redis://b"}, nil, "only one positional URL"},
		{"bad scheme", []string{"http://u:s3cret@h"}, nil, "scheme must be redis"},
		{"unparsable url", []string{"redis://u:s3cret@h:bad%zz"}, nil, "invalid URL"},
		{"bad port in url", []string{"redis://u:s3cret@h:99999"}, nil, "invalid port"},
		{"bad db in url", []string{"redis://u:s3cret@h/nope"}, nil, "invalid database"},
		{"bad REDIS_URL", nil, map[string]string{"REDIS_URL": "ftp://u:s3cret@h"}, "scheme must be redis"},
		{"inline flag value", []string{"--bogus=s3cret"}, nil, "unknown flag --bogus"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, _, err := config.Resolve(tt.args, tt.env)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("err = %v, want it to contain %q", err, tt.want)
			}
			if strings.Contains(err.Error(), "s3cret") {
				t.Errorf("error leaks the password: %v", err)
			}
		})
	}
}

func TestCONN2_CacertWithoutTLSWarns(t *testing.T) {
	_, warns, err := config.Resolve([]string{"--cacert", "/ca.pem"}, nil)
	if err != nil || len(warns) != 1 || !strings.Contains(warns[0], "--tls") {
		t.Errorf("err=%v warns=%v", err, warns)
	}
	_, warns, _ = config.Resolve([]string{"--cacert", "/ca.pem", "rediss://h"}, nil)
	if len(warns) != 0 {
		t.Errorf("warned although rediss:// implies TLS: %v", warns)
	}
}

func TestConfig_Addr(t *testing.T) {
	for cfg, want := range map[config.Config]string{
		{Host: "h", Port: 1}:   "h:1",
		{Host: "::1", Port: 2}: "[::1]:2",
	} {
		if got := cfg.Addr(); got != want {
			t.Errorf("Addr(%+v) = %q, want %q", cfg, got, want)
		}
	}
}

// --version and --help answer before any connection data is looked at, so a
// broken REDIS_URL or positional URL must not turn them into an error.
func TestCONN10_VersionAndHelpIgnoreBadConnectionInput(t *testing.T) {
	for _, flag := range []string{"--version", "--help"} {
		for name, in := range map[string]struct {
			args []string
			env  map[string]string
		}{
			"bad REDIS_URL":  {[]string{flag}, map[string]string{"REDIS_URL": "garbage"}},
			"bad positional": {[]string{"ftp://h", flag}, nil},
			"bad flag value": {[]string{flag, "-p", "nope"}, nil},
		} {
			cfg, _, err := config.Resolve(in.args, in.env)
			if err != nil {
				t.Errorf("%s with %s: err = %v", flag, name, err)
			}
			if !cfg.Version && !cfg.Help {
				t.Errorf("%s with %s: neither Version nor Help set: %+v", flag, name, cfg)
			}
		}
	}
}
