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
  --version        Print the version and exit
  --help           Print this help and exit

Environment: REDIS_URL, REDISCLI_AUTH.
Precedence: flags, positional URL, REDIS_URL, defaults.
`

// option is one command-line flag. parse turns the flag's argument (empty
// for a switch) into a patch for Config, so bad values fail while parsing;
// Resolve applies the patches over the URL and defaults.
type option struct {
	value bool // takes an argument: -p 6380 or --user=bob
	parse func(v string) (func(*Config), error)
}

var options = map[string]option{
	"-h":         str(func(c *Config, v string) { c.Host = v }),
	"-p":         num(port, func(c *Config, n int) { c.Port = n }),
	"-a":         str(func(c *Config, v string) { c.Password = v }),
	"--user":     str(func(c *Config, v string) { c.User = v }),
	"-n":         num(database, func(c *Config, n int) { c.DB = n }),
	"--cacert":   str(func(c *Config, v string) { c.CACert = v }),
	"--tls":      on(func(c *Config) { c.TLS = true }),
	"--insecure": on(func(c *Config) { c.Insecure = true }),
	"--readonly": on(func(c *Config) { c.ReadOnly = true }),
	"--version":  on(func(c *Config) { c.Version = true }),
	"--help":     on(func(c *Config) { c.Help = true }),
}

func str(set func(*Config, string)) option {
	return option{value: true, parse: func(v string) (func(*Config), error) {
		return func(c *Config) { set(c, v) }, nil
	}}
}

func num(conv func(string) (int, error), set func(*Config, int)) option {
	return option{value: true, parse: func(v string) (func(*Config), error) {
		n, err := conv(v)
		return func(c *Config) { set(c, n) }, err
	}}
}

func on(set func(*Config)) option {
	return option{parse: func(string) (func(*Config), error) { return set, nil }}
}

// cmdline is what the command line said: patches in order, the flags given
// and the positional URL.
type cmdline struct {
	patches []func(*Config)
	given   map[string]bool
	url     string
	hasURL  bool
}

// Resolve turns command-line args (without the program name) and the
// environment into a Config. Warnings are for stderr. No error text contains
// the password, even for a malformed URL.
func Resolve(args []string, env map[string]string) (Config, []string, error) {
	c, err := parseArgs(args)
	if err != nil {
		return Config{}, nil, err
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
		if cfg, err = fromURL(rawURL); err != nil {
			return Config{}, nil, err
		}
	}

	if c.given["-a"] {
		warns = append(warns, "Warning: using a password with '-a' on the command line can be seen in the process list. Use REDISCLI_AUTH instead.")
	}
	for _, patch := range c.patches {
		patch(&cfg)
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
	c := cmdline{given: map[string]bool{}}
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
		patch, err := opt.parse(val)
		if err != nil {
			return c, err
		}
		c.patches = append(c.patches, patch)
		c.given[name] = true
	}
	return c, nil
}

// fromURL parses redis:// and rediss:// URLs. Errors never echo the URL: it
// may hold a password.
func fromURL(raw string) (Config, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return Config{}, errors.New("invalid URL: cannot parse it")
	}
	cfg := Config{Host: defaultHost, Port: defaultPort}
	switch u.Scheme {
	case "redis":
	case "rediss":
		cfg.TLS = true
	default:
		return Config{}, fmt.Errorf("invalid URL: scheme must be redis:// or rediss://")
	}
	if h := u.Hostname(); h != "" {
		cfg.Host = h
	}
	if p := u.Port(); p != "" {
		if cfg.Port, err = port(p); err != nil {
			return Config{}, err
		}
	}
	if u.User != nil {
		cfg.User = u.User.Username()
		cfg.Password, _ = u.User.Password()
	}
	if p := strings.TrimPrefix(u.Path, "/"); p != "" {
		if cfg.DB, err = database(p); err != nil {
			return Config{}, err
		}
	}
	return cfg, nil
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
