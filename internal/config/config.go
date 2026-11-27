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

// flags holds what the command line set; nil/false means "not given".
type flags struct {
	host, user, password, cacert *string
	port, db                     *int
	tls, insecure, readonly      bool
	version, help                bool
	url                          string
	hasURL                       bool
}

// Resolve turns command-line args (without the program name) and the
// environment into a Config. Warnings are for stderr. No error text contains
// the password, even for a malformed URL.
func Resolve(args []string, env map[string]string) (Config, []string, error) {
	f, err := parseArgs(args)
	if err != nil {
		return Config{}, nil, err
	}
	var warns []string
	cfg := Config{Host: defaultHost, Port: defaultPort}

	// One URL source wins whole: the positional URL, else REDIS_URL. Mixing
	// parts of two URLs could send one server's credentials to another host.
	rawURL := env["REDIS_URL"]
	if f.hasURL {
		rawURL = f.url
	}
	if rawURL != "" {
		if cfg, err = fromURL(rawURL); err != nil {
			return Config{}, nil, err
		}
	}

	if f.password != nil {
		warns = append(warns, "Warning: using a password with '-a' on the command line can be seen in the process list. Use REDISCLI_AUTH instead.")
	}

	cfg.Version, cfg.Help = f.version, f.help
	if f.host != nil {
		cfg.Host = *f.host
	}
	if f.port != nil {
		cfg.Port = *f.port
	}
	if f.user != nil {
		cfg.User = *f.user
	}
	if f.password != nil {
		cfg.Password = *f.password
	}
	if f.db != nil {
		cfg.DB = *f.db
	}
	if f.cacert != nil {
		cfg.CACert = *f.cacert
	}
	cfg.TLS = cfg.TLS || f.tls
	cfg.Insecure, cfg.ReadOnly = f.insecure, f.readonly
	if cfg.Password == "" {
		cfg.Password = env["REDISCLI_AUTH"]
	}
	if cfg.CACert != "" && !cfg.TLS {
		warns = append(warns, "Warning: --cacert has no effect without --tls (or a rediss:// URL).")
	}
	return cfg, warns, nil
}

func parseArgs(args []string) (flags, error) {
	var f flags
	for i := 0; i < len(args); i++ {
		a := args[i]
		name, val, inline := a, "", false
		if strings.HasPrefix(a, "--") {
			if k, v, ok := strings.Cut(a, "="); ok {
				name, val, inline = k, v, true
			}
		}
		// value fetches the flag's argument.
		value := func() (string, error) {
			if inline {
				return val, nil
			}
			if i+1 >= len(args) {
				return "", fmt.Errorf("flag %s needs a value", name)
			}
			i++
			return args[i], nil
		}
		var err error
		var s string
		switch name {
		case "-h":
			if s, err = value(); err == nil {
				f.host = &s
			}
		case "-p":
			if s, err = value(); err == nil {
				var n int
				if n, err = port(s); err == nil {
					f.port = &n
				}
			}
		case "-a":
			if s, err = value(); err == nil {
				f.password = &s
			}
		case "--user":
			if s, err = value(); err == nil {
				f.user = &s
			}
		case "-n":
			if s, err = value(); err == nil {
				var n int
				if n, err = database(s); err == nil {
					f.db = &n
				}
			}
		case "--cacert":
			if s, err = value(); err == nil {
				f.cacert = &s
			}
		case "--tls":
			f.tls = true
		case "--insecure":
			f.insecure = true
		case "--readonly":
			f.readonly = true
		case "--version":
			f.version = true
		case "--help":
			f.help = true
		default:
			if strings.HasPrefix(a, "-") && a != "-" {
				return f, fmt.Errorf("unknown flag %s (try --help)", name)
			}
			if f.hasURL {
				return f, errors.New("only one positional URL is allowed")
			}
			f.url, f.hasURL = a, true
		}
		if err != nil {
			return f, err
		}
	}
	return f, nil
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
