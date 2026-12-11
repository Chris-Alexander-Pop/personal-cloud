package vm

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// ErrHelp means the user asked for usage.
var ErrHelp = errors.New("help")

// DefaultSSH is the SSH config Host used when no host is configured.
const DefaultSSH = "deploy"

// HealthFlags is `pc vm health` without reading the config file.
type HealthFlags struct {
	Interval time.Duration
	Once     bool
	Host     string
}

// ParseHealthArgs reads health flags. The default interval is 2s.
// Intervals under 500ms are rejected so a watch cannot hammer SSH.
func ParseHealthArgs(args []string) (HealthFlags, error) {
	f := HealthFlags{Interval: 2 * time.Second}
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "-h" || a == "--help" || a == "help":
			return HealthFlags{}, ErrHelp
		case a == "--once":
			f.Once = true
		case a == "--host" || a == "-H":
			i++
			if i >= len(args) {
				return HealthFlags{}, fmt.Errorf("--host requires an SSH config Host (for example deploy)")
			}
			f.Host = args[i]
		case strings.HasPrefix(a, "--host="):
			f.Host = strings.TrimPrefix(a, "--host=")
		case a == "--interval" || a == "-i":
			i++
			if i >= len(args) {
				return HealthFlags{}, fmt.Errorf("--interval requires a value (for example 2s)")
			}
			d, err := parseInterval(args[i])
			if err != nil {
				return HealthFlags{}, err
			}
			f.Interval = d
		case strings.HasPrefix(a, "--interval="):
			d, err := parseInterval(strings.TrimPrefix(a, "--interval="))
			if err != nil {
				return HealthFlags{}, err
			}
			f.Interval = d
		case strings.HasPrefix(a, "-"):
			return HealthFlags{}, fmt.Errorf("unknown flag %s (try: pc vm health --help)", a)
		default:
			return HealthFlags{}, fmt.Errorf("unexpected argument %q", a)
		}
	}
	if f.Interval < 500*time.Millisecond {
		return HealthFlags{}, fmt.Errorf("--interval must be at least 500ms")
	}
	return f, nil
}

func parseInterval(s string) (time.Duration, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, fmt.Errorf("--interval requires a value (for example 2s)")
	}
	if d, err := time.ParseDuration(s); err == nil {
		return d, nil
	}
	n, err := strconv.Atoi(s)
	if err != nil || n < 0 {
		return 0, fmt.Errorf("invalid --interval %q (try 2s)", s)
	}
	return time.Duration(n) * time.Second, nil
}

// SSHHost picks the SSH config Host. An explicit flag wins, then vm.ssh
// from the config file, then DefaultSSH. Health does not need the rest of
// the pc config.
func SSHHost(flag, configured string) (string, error) {
	host := strings.TrimSpace(flag)
	if host == "" {
		host = strings.TrimSpace(configured)
	}
	if host == "" {
		host = DefaultSSH
	}
	if err := ValidateHost(host); err != nil {
		return "", err
	}
	return host, nil
}

// ValidateHost rejects values that could be read as an ssh option.
func ValidateHost(host string) error {
	if host == "" {
		return fmt.Errorf("vm.ssh is empty")
	}
	if strings.HasPrefix(host, "-") {
		return fmt.Errorf("vm.ssh %q must not start with '-'", host)
	}
	for _, r := range host {
		if r < 0x21 || r == 0x7f {
			return fmt.Errorf("vm.ssh %q contains whitespace or control characters", host)
		}
	}
	return nil
}
