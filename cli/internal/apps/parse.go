package apps

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Inventory is one remote snapshot of stacks, routes, and containers.
type Inventory struct {
	Host       string
	Stacks     []StackRef
	Routes     []Route
	Projects   []ComposeProject
	Containers []Container
	Taken      time.Time
}

// StackRef is a compose file found on disk.
type StackRef struct {
	Name    string
	Kind    string // app, platform
	Compose string
}

// Route is a Caddy site or Cloudflare hostname.
type Route struct {
	Site     string
	Host     string
	Exposure string
}

// ComposeProject is one `docker compose ls` row.
type ComposeProject struct {
	Name        string `json:"Name"`
	Status      string `json:"Status"`
	ConfigFiles string `json:"ConfigFiles"`
}

// Container is one Docker container from inspect + ports.
type Container struct {
	Name     string
	Project  string
	Service  string
	State    string
	Health   string
	Image    string
	Started  time.Time
	ExitCode int
	Restarts int
	Ports    string
}

// Parse reads collectScript output.
func Parse(raw string) (Inventory, error) {
	inv := Inventory{Taken: time.Now()}
	ports := map[string]string{}
	sawHost := false
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimRight(line, "\r")
		if line == "" {
			continue
		}
		kind, rest, ok := strings.Cut(line, "|")
		if !ok {
			return Inventory{}, fmt.Errorf("bad inventory line %q", line)
		}
		switch kind {
		case "host":
			inv.Host = rest
			sawHost = true
		case "stack":
			name, kindCompose, ok := strings.Cut(rest, "|")
			if !ok {
				return Inventory{}, fmt.Errorf("bad stack line %q", line)
			}
			kindName, compose, ok := strings.Cut(kindCompose, "|")
			if !ok {
				return Inventory{}, fmt.Errorf("bad stack line %q", line)
			}
			inv.Stacks = append(inv.Stacks, StackRef{Name: name, Kind: kindName, Compose: compose})
		case "route":
			site, hostExp, ok := strings.Cut(rest, "|")
			if !ok {
				return Inventory{}, fmt.Errorf("bad route line %q", line)
			}
			host, exposure, ok := strings.Cut(hostExp, "|")
			if !ok {
				return Inventory{}, fmt.Errorf("bad route line %q", line)
			}
			inv.Routes = append(inv.Routes, Route{Site: site, Host: host, Exposure: exposure})
		case "composels":
			rest = strings.TrimSpace(rest)
			if rest == "" || rest == "null" {
				continue
			}
			var projects []ComposeProject
			if err := json.Unmarshal([]byte(rest), &projects); err != nil {
				return Inventory{}, fmt.Errorf("compose ls json: %w", err)
			}
			inv.Projects = projects
		case "ctr":
			c, err := parseContainer(rest)
			if err != nil {
				return Inventory{}, err
			}
			inv.Containers = append(inv.Containers, c)
		case "ports":
			name, p, ok := strings.Cut(rest, "|")
			if !ok {
				return Inventory{}, fmt.Errorf("bad ports line %q", line)
			}
			ports[name] = p
		default:
			return Inventory{}, fmt.Errorf("unknown inventory record %q", kind)
		}
	}
	if !sawHost {
		return Inventory{}, fmt.Errorf("inventory missing host")
	}
	for i := range inv.Containers {
		if p, ok := ports[inv.Containers[i].Name]; ok {
			inv.Containers[i].Ports = p
		}
	}
	return inv, nil
}

func parseContainer(rest string) (Container, error) {
	parts := strings.Split(rest, "|")
	if len(parts) != 9 {
		return Container{}, fmt.Errorf("bad container line %q", rest)
	}
	exit, err := strconv.Atoi(parts[7])
	if err != nil {
		return Container{}, fmt.Errorf("container %s exit code: %w", parts[0], err)
	}
	restarts, err := strconv.Atoi(parts[8])
	if err != nil {
		return Container{}, fmt.Errorf("container %s restarts: %w", parts[0], err)
	}
	started, _ := time.Parse(time.RFC3339Nano, parts[6])
	if started.IsZero() {
		started, _ = time.Parse(time.RFC3339, parts[6])
	}
	health := parts[4]
	if health == "" || health == "<no value>" {
		health = "none"
	}
	project := parts[1]
	if project == "<no value>" {
		project = ""
	}
	service := parts[2]
	if service == "<no value>" {
		service = ""
	}
	return Container{
		Name:     parts[0],
		Project:  project,
		Service:  service,
		State:    parts[3],
		Health:   health,
		Image:    parts[5],
		Started:  started,
		ExitCode: exit,
		Restarts: restarts,
	}, nil
}
