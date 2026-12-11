package manifest

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"gopkg.in/yaml.v3"
)

const FileName = ".personal-cloud.yaml"

type Manifest struct {
	Name     string   `yaml:"name"`
	Image    string   `yaml:"image"`
	Build    Build    `yaml:"build"`
	Service  Service  `yaml:"service"`
	Route    Route    `yaml:"route"`
	Compose  Compose  `yaml:"compose"`
	Database Database `yaml:"database"`
	Test     string   `yaml:"test"`
}

type Build struct {
	Context    string `yaml:"context"`
	Dockerfile string `yaml:"dockerfile"`
}

type Service struct {
	Container  string `yaml:"container"`
	Port       int    `yaml:"port"`
	HealthPath string `yaml:"health_path"`
}

type Route struct {
	Exposure string `yaml:"exposure"` // public | private | cloudflare
	Host     string `yaml:"host"`
	// Origin is how cloudflared reaches the container.
	// http is HTTP/1.1. http2 is gRPC: a private TLS hop, then h2c.
	Origin string `yaml:"origin"`
}

// Templates that bind the VM. A Cloudflare route in front of them would
// still leave the service reachable on the host, past the tunnel.
// with-postgres and with-db are allowed: the database is only on the
// app internal network and the template publishes no host port.
var cloudflareHostBoundTemplates = map[string]struct{}{
	"host-network":          {},
	"with-data-volume-host": {},
	"with-minio":            {},
	"storage-minio":         {},
	"with-music-stack":      {},
	"with-git-server":       {},
}

var (
	routeHostPattern = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?(\.[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?)+$`)
	tokenPattern     = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,62}$`)
	containerPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,62}$`)
)

type Compose struct {
	Template string   `yaml:"template"`
	EnvFile  string   `yaml:"env_file"`
	Database Database `yaml:"database"`
}

// ComposeTemplates are allowed compose.template values.
var ComposeTemplates = []string{
	"default",
	"with-postgres",
	"with-db",
	"with-media-volume",
	"with-data-volume",
	"host-network",
	"with-data-volume-host",
	"with-minio",
	"storage-minio",
	"with-music-stack",
	"with-git-server",
}

// ValidComposeTemplate reports whether name is a known template.
func ValidComposeTemplate(name string) bool {
	for _, t := range ComposeTemplates {
		if t == name {
			return true
		}
	}
	return false
}

// Find walks from dir upward for .personal-cloud.yaml.
func Find(start string) (string, *Manifest, error) {
	dir, err := filepath.Abs(start)
	if err != nil {
		return "", nil, err
	}
	for {
		path := filepath.Join(dir, FileName)
		if _, err := os.Stat(path); err == nil {
			m, err := Load(path)
			return dir, m, err
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", nil, fmt.Errorf("%s not found from %s", FileName, start)
		}
		dir = parent
	}
}

func Load(path string) (*Manifest, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	m, err := Parse(data)
	if err != nil {
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}
	return m, nil
}

// Parse unmarshals a .personal-cloud.yaml document.
func Parse(data []byte) (*Manifest, error) {
	if len(strings.TrimSpace(string(data))) == 0 {
		return nil, fmt.Errorf("manifest is empty")
	}
	var m Manifest
	if err := yaml.Unmarshal(data, &m); err != nil {
		return nil, err
	}
	m.applyDefaults()
	return &m, nil
}

func (m *Manifest) applyDefaults() {
	if m.Compose.Template == "" {
		m.Compose.Template = "default"
	}
	m.Route.Exposure = strings.ToLower(strings.TrimSpace(m.Route.Exposure))
	if m.Route.Exposure == "" {
		m.Route.Exposure = "public"
	}
	m.Route.Origin = strings.ToLower(strings.TrimSpace(m.Route.Origin))
	if m.Route.Origin == "" {
		m.Route.Origin = "http"
	}
	m.Route.Host = strings.ToLower(strings.TrimSpace(m.Route.Host))
	if m.Service.HealthPath == "" {
		m.Service.HealthPath = "/health"
	}
	if m.Compose.EnvFile == "" && m.Name != "" {
		m.Compose.EnvFile = fmt.Sprintf("/opt/personal-cloud/apps/%s/.env", m.Name)
	}
}

func (m *Manifest) Validate(repoRoot string) error {
	var errs []error
	if m.Name == "" {
		errs = append(errs, errors.New("name is required"))
	}
	if m.Image == "" {
		errs = append(errs, errors.New("image is required"))
	}
	if m.Build.Context == "" {
		errs = append(errs, errors.New("build.context is required"))
	}
	if m.Build.Dockerfile == "" {
		errs = append(errs, errors.New("build.dockerfile is required"))
	}
	if m.Service.Container == "" {
		errs = append(errs, errors.New("service.container is required"))
	}
	if m.Service.Port <= 0 {
		errs = append(errs, errors.New("service.port must be positive"))
	}
	if err := m.ValidateForExposure(m.Route.Exposure); err != nil {
		errs = append(errs, err)
	}
	if !ValidComposeTemplate(m.Compose.Template) {
		errs = append(errs, fmt.Errorf("compose.template must be one of %s, got %q", strings.Join(ComposeTemplates, ", "), m.Compose.Template))
	}
	if _, err := m.ResolveDatabase(); err != nil {
		errs = append(errs, err)
	}

	if repoRoot != "" {
		df := filepath.Join(repoRoot, m.Build.Dockerfile)
		if _, err := os.Stat(df); err != nil {
			alt := filepath.Join(repoRoot, m.Build.Context, m.Build.Dockerfile)
			if _, altErr := os.Stat(alt); altErr != nil {
				errs = append(errs, fmt.Errorf("dockerfile not found: %s", df))
			}
		}
		ctx := filepath.Join(repoRoot, m.Build.Context)
		if st, err := os.Stat(ctx); err != nil || !st.IsDir() {
			errs = append(errs, fmt.Errorf("build.context not found: %s", ctx))
		}
	}

	if len(errs) > 0 {
		return errors.Join(errs...)
	}
	return nil
}

// ValidateForExposure checks the route that will actually be provisioned.
// Ship flags can override the manifest exposure.
func (m *Manifest) ValidateForExposure(exposure string) error {
	exposure = strings.ToLower(strings.TrimSpace(exposure))
	origin := strings.ToLower(strings.TrimSpace(m.Route.Origin))
	if origin == "" {
		origin = "http"
	}
	var errs []error
	switch exposure {
	case "public", "private", "cloudflare":
	default:
		errs = append(errs, fmt.Errorf("route.exposure must be public, private, or cloudflare, got %q", exposure))
	}
	switch origin {
	case "http", "http2":
	default:
		errs = append(errs, fmt.Errorf("route.origin must be http or http2, got %q", m.Route.Origin))
	}
	if origin == "http2" && exposure != "cloudflare" {
		errs = append(errs, errors.New("route.origin http2 is only valid when exposure is cloudflare"))
	}
	if exposure == "public" || exposure == "cloudflare" {
		if m.Route.Host == "" {
			errs = append(errs, fmt.Errorf("route.host is required when exposure is %s", exposure))
		} else if !routeHostPattern.MatchString(m.Route.Host) {
			errs = append(errs, fmt.Errorf("route.host must be a DNS name with no wildcard, got %q", m.Route.Host))
		}
	}
	if exposure == "cloudflare" {
		if _, blocked := cloudflareHostBoundTemplates[m.Compose.Template]; blocked {
			errs = append(errs, fmt.Errorf("compose.template %q listens on the VM, so exposure cloudflare would not hide it", m.Compose.Template))
		}
		if m.Name != "" && !tokenPattern.MatchString(m.Name) {
			errs = append(errs, fmt.Errorf("name must be a lowercase token for a tunnel route, got %q", m.Name))
		}
		if m.Service.Container != "" && !containerPattern.MatchString(m.Service.Container) {
			errs = append(errs, fmt.Errorf("service.container must be a lowercase token for a tunnel route, got %q", m.Service.Container))
		}
	}
	if len(errs) > 0 {
		return errors.Join(errs...)
	}
	return nil
}

// PrivateHost returns the default private route hostname.
func (m *Manifest) PrivateHost(tailnetBase string) string {
	base := strings.TrimPrefix(strings.TrimSpace(tailnetBase), ".")
	return fmt.Sprintf("%s.%s", m.Name, base)
}

// ResolvedHost returns route host for the given exposure override (empty = use manifest).
func (m *Manifest) ResolvedHost(exposure, tailnetBase string) string {
	if strings.ToLower(exposure) == "private" {
		if m.Route.Host != "" {
			return m.Route.Host
		}
		return m.PrivateHost(tailnetBase)
	}
	return m.Route.Host
}
