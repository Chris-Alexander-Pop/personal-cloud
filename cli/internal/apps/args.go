package apps

import (
	"fmt"
	"strings"

	"github.com/your-org/personal-cloud/cli/internal/vm"
)

// ErrHelp means the user asked for usage.
var ErrHelp = vm.ErrHelp

// Flags is `pc apps` without reading the config file.
type Flags struct {
	Host string
	Name string
}

// ParseArgs reads `pc apps` flags and an optional deployment name.
func ParseArgs(args []string) (Flags, error) {
	var f Flags
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "-h" || a == "--help" || a == "help":
			return Flags{}, ErrHelp
		case a == "--host" || a == "-H":
			i++
			if i >= len(args) {
				return Flags{}, fmt.Errorf("--host requires an SSH config Host (for example deploy)")
			}
			f.Host = args[i]
		case strings.HasPrefix(a, "--host="):
			f.Host = strings.TrimPrefix(a, "--host=")
		case strings.HasPrefix(a, "-"):
			return Flags{}, fmt.Errorf("unknown flag %s (try: pc apps --help)", a)
		default:
			if f.Name != "" {
				return Flags{}, fmt.Errorf("unexpected argument %q", a)
			}
			if err := validName(a); err != nil {
				return Flags{}, err
			}
			f.Name = a
		}
	}
	return f, nil
}

func validName(name string) error {
	if name == "" {
		return fmt.Errorf("deployment name is empty")
	}
	if strings.HasPrefix(name, "-") {
		return fmt.Errorf("deployment name %q must not start with '-'", name)
	}
	for _, r := range name {
		if r < 0x21 || r == 0x7f || r == '/' || r == '|' {
			return fmt.Errorf("deployment name %q is not a safe app name", name)
		}
	}
	return nil
}
