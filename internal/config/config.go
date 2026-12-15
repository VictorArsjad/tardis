// Package config resolves how tardis connects: flags, a positional URL,
// REDIS_URL, REDISCLI_AUTH and defaults (PRD CONN-2..5, CONN-11). It is a pure
// function of the arguments and an environment map, so it runs before the UI
// exists and is tested without a terminal.
package config

import (
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
)

const (
	defaultHost = "127.0.0.1"
	defaultPort = 6379
)

// Config is a resolved connection. Password must never be logged or shown.
type Config struct {
	Host     string
	Port     int
	User     string
	Password string
	DB       int
	TLS      bool
	CACert   string
	Insecure bool
	ReadOnly bool
	Minimal  bool // --minimal was given: start in minimal mode (MIN-7)
	Version  bool // --version was given: print it and exit
	Help     bool // --help was given: print Usage and exit
}

// Addr is host:port, with IPv6 literals bracketed.
func (c Config) Addr() string {
	h := c.Host
	if strings.Contains(h, ":") {
		h = "[" + h + "]"
	}
	return h + ":" + strconv.Itoa(c.Port)
}

// Usage is the --help text.
const Usage = `Usage: tardis [options] [redis://[user:password@]host[:port][/db] | rediss://...]

Options (redis-cli compatible):
  -h <host>        Server host (default 127.0.0.1)
  -p <port>        Server port (default 6379)
  -a <password>    Password (visible in the process list; prefer REDISCLI_AUTH)
  --user <name>    ACL user name
  -n <db>          Database number (default 0)
  --tls            Connect over TLS (implied by rediss://)
  --cacert <file>  CA certificate for verifying the server
  --insecure       Skip server certificate verification
  --readonly       Start in read-only mode
  --minimal        Start in minimal mode
  --version        Print the version and exit
  --help           Print this help and exit

Environment: REDIS_URL, REDISCLI_AUTH.
Precedence: flags, positional URL, REDIS_URL, defaults.
`

// option is one command-line flag. apply sets the flag's value (empty for a
// switch) on a Config; Resolve applies the flags in order over the URL and
// defaults.
type option struct {
	value bool // takes an argument: -p 6380 or --user=bob
	apply func(c *Config, v string) error
}

var options = map[string]option{
	"-h":         {true, func(c *Config, v string) error { c.Host = v; return nil }},
	"-p":         {true, func(c *Config, v string) (err error) { c.Port, err = port(v); return }},
	"-a":         {true, func(c *Config, v string) error { c.Password = v; return nil }},
	"--user":     {true, func(c *Config, v string) error { c.User = v; return nil }},
	"-n":         {true, func(c *Config, v string) (err error) { c.DB, err = database(v); return }},
	"--cacert":   {true, func(c *Config, v string) error { c.CACert = v; return nil }},
	"--tls":      {false, func(c *Config, _ string) error { c.TLS = true; return nil }},
	"--insecure": {false, func(c *Config, _ string) error { c.Insecure = true; return nil }},
	"--readonly": {false, func(c *Config, _ string) error { c.ReadOnly = true; return nil }},
	"--minimal":  {false, func(c *Config, _ string) error { c.Minimal = true; return nil }},
	// --version and --help are answered by Resolve before any connection data
	// is looked at; they take no part in building the Config.
	"--version": {false, func(*Config, string) error { return nil }},
	"--help":    {false, func(*Config, string) error { return nil }},
}

// given is one flag as typed: its table entry and its argument.
type given struct {
	opt option
	val string
}

// cmdline is what the command line said: the flags in order, whether -a was
// among them, and the positional URL.
type cmdline struct {
	flags        []given
	passwordFlag bool
	version      bool
	help         bool
	url          string
	hasURL       bool
}

// Resolve turns command-line args (without the program name) and the
// environment into a Config. Warnings are for stderr. No error text contains
// the password, even for a malformed URL.
func Resolve(args []string, env map[string]string) (Config, []string, error) {
	c, err := parseArgs(args)
	if err != nil {
		return Config{}, nil, err
	}
	if c.version || c.help {
		return Config{Version: c.version, Help: c.help}, nil, nil
	}
	var warns []string
	cfg := Config{Host: defaultHost, Port: defaultPort}

	// One URL source wins whole: the positional URL, else REDIS_URL. Mixing
	// parts of two URLs could send one server's credentials to another host.
	rawURL := env["REDIS_URL"]
	if c.hasURL {
		rawURL = c.url
	}
	if rawURL != "" {
		if err := fromURL(rawURL, &cfg); err != nil {
			return Config{}, nil, err
		}
	}

	if c.passwordFlag {
		warns = append(warns, "Warning: using a password with '-a' on the command line can be seen in the process list. Use REDISCLI_AUTH instead.")
	}
	for _, g := range c.flags {
		if err := g.opt.apply(&cfg, g.val); err != nil {
			return Config{}, nil, err
		}
	}
	if cfg.Password == "" {
		cfg.Password = env["REDISCLI_AUTH"]
	}
	if cfg.CACert != "" && !cfg.TLS {
		warns = append(warns, "Warning: --cacert has no effect without --tls (or a rediss:// URL).")
	}
	return cfg, warns, nil
}

func parseArgs(args []string) (cmdline, error) {
	var c cmdline
	for i := 0; i < len(args); i++ {
		a := args[i]
		name, val, inline := a, "", false
		if strings.HasPrefix(a, "--") {
			name, val, inline = strings.Cut(a, "=")
		}
		opt, ok := options[name]
		if !ok {
			if strings.HasPrefix(a, "-") && a != "-" {
				return c, fmt.Errorf("unknown flag %s (try --help)", name)
			}
			if c.hasURL {
				return c, errors.New("only one positional URL is allowed")
			}
			c.url, c.hasURL = a, true
			continue
		}
		if opt.value && !inline {
			if i+1 >= len(args) {
				return c, fmt.Errorf("flag %s needs a value", name)
			}
			i++
			val = args[i]
		}
		c.flags = append(c.flags, given{opt, val})
		c.passwordFlag = c.passwordFlag || name == "-a"
		c.version = c.version || name == "--version"
		c.help = c.help || name == "--help"
	}
	return c, nil
}

// fromURL parses a redis:// or rediss:// URL into cfg, which already holds the
// defaults. Errors never echo the URL: it may hold a password.
func fromURL(raw string, cfg *Config) error {
	u, err := url.Parse(raw)
	if err != nil {
		return errors.New("invalid URL: cannot parse it")
	}
	switch u.Scheme {
	case "redis":
	case "rediss":
		cfg.TLS = true
	default:
		return errors.New("invalid URL: scheme must be redis:// or rediss://")
	}
	if h := u.Hostname(); h != "" {
		cfg.Host = h
	}
	if p := u.Port(); p != "" {
		if cfg.Port, err = port(p); err != nil {
			return err
		}
	}
	if u.User != nil {
		cfg.User = u.User.Username()
		cfg.Password, _ = u.User.Password()
	}
	if p := strings.TrimPrefix(u.Path, "/"); p != "" {
		if cfg.DB, err = database(p); err != nil {
			return err
		}
	}
	return nil
}

func port(s string) (int, error) {
	n, err := strconv.Atoi(s)
	if err != nil || n < 1 || n > 65535 {
		return 0, fmt.Errorf("invalid port %q: want 1-65535", s)
	}
	return n, nil
}

func database(s string) (int, error) {
	n, err := strconv.Atoi(s)
	if err != nil || n < 0 {
		return 0, fmt.Errorf("invalid database %q: want a number, 0 or more", s)
	}
	return n, nil
}
