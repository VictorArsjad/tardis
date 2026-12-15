// Package version holds the build version and the --version output (PRD
// CONN-10, mockup h).
package version

import "strings"

// Version is overridden at build time: -ldflags "-X github.com/VictorArsjad/tardis/internal/version.Version=1.0.0".
var Version = "dev"

const (
	// LongName is shown under the logo.
	LongName = "Terminal Access for Remote DIctionary Server"

	logo = `████████╗ █████╗ ██████╗ ██████╗ ██╗███████╗
╚══██╔══╝██╔══██╗██╔══██╗██╔══██╗██║██╔════╝
   ██║   ███████║██████╔╝██║  ██║██║███████╗
   ██║   ██╔══██║██╔══██╗██║  ██║██║╚════██║
   ██║   ██║  ██║██║  ██║██████╔╝██║███████║
   ╚═╝   ╚═╝  ╚═╝╚═╝  ╚═╝╚═════╝ ╚═╝╚══════╝`
)

// Text is what `tardis --version` prints: the logo, the long name and the
// version, or the plain line `tardis v<version>` on an ASCII-only terminal.
func Text(version string, env map[string]string) string {
	if ASCIIOnly(env) {
		return "tardis v" + version + "\n"
	}
	return logo + "\n" + LongName + "\nv" + version + "\n"
}

// ASCIIOnly reports whether the terminal can't be trusted with block
// characters: TERM=dumb, or a locale that is not UTF-8. The locale is the
// first non-empty of LC_ALL, LC_CTYPE, LANG; none at all counts as not UTF-8.
func ASCIIOnly(env map[string]string) bool {
	if env["TERM"] == "dumb" {
		return true
	}
	for _, k := range []string{"LC_ALL", "LC_CTYPE", "LANG"} {
		if v := env[k]; v != "" {
			v = strings.ToLower(v)
			return !strings.Contains(v, "utf-8") && !strings.Contains(v, "utf8")
		}
	}
	return true
}
