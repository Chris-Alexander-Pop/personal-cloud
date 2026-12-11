package manifest

import (
	"fmt"
	"regexp"
	"strings"
)

const (
	maxImageLen   = 512
	maxValueLen   = 1024
	maxCommandLen = 256
)

var (
	imageRefPattern = regexp.MustCompile(`^(?:[a-z0-9](?:[a-z0-9._-]*[a-z0-9])?)(?:/[a-z0-9](?:[a-z0-9._-]*[a-z0-9])?)*(?::[A-Za-z0-9_][A-Za-z0-9_.-]{0,127})?(?:@sha256:[a-f0-9]{64})?$`)
	servicePattern  = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,62}$`)
	identPattern    = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,62}$`)
	dataDirPattern  = regexp.MustCompile(`^/(?:[A-Za-z0-9._-]+)(?:/[A-Za-z0-9._-]+)*$`)
	envKeyPattern   = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,127}$`)
	healthPattern   = regexp.MustCompile(`^[A-Za-z0-9_ ./:@=|+-]+$`)
	commandPattern  = regexp.MustCompile(`^[A-Za-z0-9_./:@=+,~-]+$`)
	shellPattern    = regexp.MustCompile(`^[A-Za-z0-9_ ./:@=+,~-]+$`)
)

func validImageRef(s string) error {
	if s == "" {
		return fmt.Errorf("is required")
	}
	if len(s) > maxImageLen || strings.Contains(s, "..") || !imageRefPattern.MatchString(s) {
		return fmt.Errorf("must be a lowercase image reference, optional tag, optional @sha256 digest")
	}
	return nil
}

func validServiceName(s string) error {
	if !servicePattern.MatchString(s) {
		return fmt.Errorf("must be a compose service name")
	}
	if s == "server" {
		return fmt.Errorf("must not be %q (that name is the app service)", s)
	}
	return nil
}

func validIdent(field, s string) error {
	if !identPattern.MatchString(s) {
		return fmt.Errorf("%s must be a letter or underscore followed by letters, digits, or underscores", field)
	}
	return nil
}

func validDataDir(s string) error {
	if len(s) > maxValueLen || !dataDirPattern.MatchString(s) {
		return fmt.Errorf("must be an absolute path")
	}
	for _, seg := range strings.Split(s, "/") {
		if seg == "." || seg == ".." {
			return fmt.Errorf("must not contain . or ..")
		}
	}
	return nil
}

func validEnvKey(s string) error {
	if !envKeyPattern.MatchString(s) {
		return fmt.Errorf("must be an environment variable name")
	}
	return nil
}

func validHealthcheck(s string) error {
	if len(s) > maxCommandLen || !healthPattern.MatchString(s) {
		return fmt.Errorf("must be a single command without shell substitution")
	}
	return nil
}

func validCommand(s string, shell bool) error {
	if s == "" || len(s) > maxCommandLen {
		return fmt.Errorf("arguments must be non-empty and at most %d bytes", maxCommandLen)
	}
	pat := commandPattern
	if shell {
		pat = shellPattern
	}
	if !pat.MatchString(s) {
		return fmt.Errorf("arguments cannot contain shell metacharacters")
	}
	return nil
}

func validInterpolated(field, s string, allowEmpty bool) error {
	if s == "" && allowEmpty {
		return nil
	}
	if s == "" || len(s) > maxValueLen {
		return fmt.Errorf("%s must be 1-%d characters", field, maxValueLen)
	}
	if strings.ContainsAny(s, "\r\n\t`\\\"") || strings.Contains(s, "$(") {
		return fmt.Errorf("%s cannot contain quotes, backslashes, newlines, or command substitution", field)
	}
	for i := 0; i < len(s); i++ {
		if s[i] < 0x20 || s[i] > 0x7e {
			return fmt.Errorf("%s must be printable ASCII", field)
		}
	}
	rest := s
	for {
		i := strings.IndexByte(rest, '$')
		if i < 0 {
			return nil
		}
		rest = rest[i:]
		if !strings.HasPrefix(rest, "${") {
			return fmt.Errorf("%s may only use ${NAME} interpolation", field)
		}
		end := strings.IndexByte(rest, '}')
		if end < 0 {
			return fmt.Errorf("%s has an unclosed interpolation", field)
		}
		name := rest[2:end]
		if !envKeyPattern.MatchString(name) {
			return fmt.Errorf("%s interpolation ${%s} is not a variable name", field, name)
		}
		rest = rest[end+1:]
	}
}
