package apps

import (
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	StatusRunning  = "running"
	StatusDegraded = "degraded"
	StatusStopped  = "stopped"
)

// Deployment is one compose stack or leftover container group.
type Deployment struct {
	Name       string
	Kind       string // platform, app, other, container
	Status     string
	Health     string
	Compose    string
	Image      string
	Routes     []Route
	Containers []Container
	Running    int
	Live       int
	Started    time.Time
}

// Summary counts deployments by derived status.
type Summary struct {
	Running  int
	Degraded int
	Stopped  int
}

// Build turns an inventory into deployments, platform first, then apps, then other.
func Build(inv Inventory) []Deployment {
	byName := map[string]*Deployment{}
	var order []string

	add := func(d Deployment) {
		if _, ok := byName[d.Name]; ok {
			return
		}
		cp := d
		byName[d.Name] = &cp
		order = append(order, d.Name)
	}

	for _, s := range inv.Stacks {
		kind := s.Kind
		if kind == "" {
			kind = "app"
		}
		add(Deployment{Name: s.Name, Kind: kind, Compose: s.Compose})
	}
	for _, p := range inv.Projects {
		if _, ok := byName[p.Name]; ok {
			if byName[p.Name].Compose == "" {
				byName[p.Name].Compose = p.ConfigFiles
			}
			continue
		}
		kind := "other"
		if p.Name == "platform" {
			kind = "platform"
		}
		add(Deployment{Name: p.Name, Kind: kind, Compose: p.ConfigFiles})
	}

	assigned := map[string]bool{}
	for i := range inv.Containers {
		c := inv.Containers[i]
		name := c.Project
		if name == "" && strings.EqualFold(c.State, "running") {
			name = matchOrphan(c.Name, order, byName)
		}
		if name == "" {
			continue
		}
		d, ok := byName[name]
		if !ok {
			continue
		}
		d.Containers = append(d.Containers, c)
		assigned[c.Name] = true
	}

	for _, c := range inv.Containers {
		if assigned[c.Name] {
			continue
		}
		if !strings.EqualFold(c.State, "running") {
			continue
		}
		add(Deployment{Name: c.Name, Kind: "container"})
		byName[c.Name].Containers = append(byName[c.Name].Containers, c)
	}

	for _, r := range inv.Routes {
		name := matchRoute(r.Site, order, byName)
		if name == "" {
			continue
		}
		byName[name].Routes = append(byName[name].Routes, r)
	}

	out := make([]Deployment, 0, len(order))
	for _, name := range order {
		d := *byName[name]
		sortContainers(d.Containers)
		derive(&d)
		out = append(out, d)
	}
	sortDeployments(out)
	return out
}

// Find returns one deployment by name.
func Find(list []Deployment, name string) (Deployment, bool) {
	for _, d := range list {
		if d.Name == name {
			return d, true
		}
	}
	return Deployment{}, false
}

// Summarize counts running, degraded, and stopped deployments.
func Summarize(list []Deployment) Summary {
	var s Summary
	for _, d := range list {
		switch d.Status {
		case StatusDegraded:
			s.Degraded++
		case StatusStopped:
			s.Stopped++
		default:
			s.Running++
		}
	}
	return s
}

func derive(d *Deployment) {
	d.Health = "none"
	healthy := 0
	unhealthy := 0
	starting := 0
	var primary *Container
	for i := range d.Containers {
		c := &d.Containers[i]
		if isOneShotDone(*c) {
			continue
		}
		d.Live++
		if strings.EqualFold(c.State, "running") {
			d.Running++
			if d.Started.IsZero() || (!c.Started.IsZero() && c.Started.Before(d.Started)) {
				d.Started = c.Started
			}
		}
		switch strings.ToLower(c.Health) {
		case "unhealthy":
			unhealthy++
		case "healthy":
			healthy++
		case "starting":
			starting++
		}
		if betterPrimary(primary, c) {
			primary = c
		}
	}
	if primary != nil {
		d.Image = primary.Image
		if d.Started.IsZero() {
			d.Started = primary.Started
		}
	}
	switch {
	case unhealthy > 0:
		d.Health = "unhealthy"
	case starting > 0:
		d.Health = "starting"
	case healthy > 0:
		d.Health = "healthy"
	}

	failed := false
	for _, c := range d.Containers {
		if isOneShotDone(c) {
			continue
		}
		if !strings.EqualFold(c.State, "running") {
			failed = true
			break
		}
	}

	switch {
	case d.Live == 0:
		d.Status = StatusStopped
	case d.Running == 0:
		d.Status = StatusStopped
	case failed || unhealthy > 0 || d.Running < d.Live:
		d.Status = StatusDegraded
	default:
		d.Status = StatusRunning
	}
}

func isOneShotDone(c Container) bool {
	if !strings.EqualFold(c.State, "exited") {
		return false
	}
	if c.ExitCode != 0 {
		return false
	}
	svc := strings.ToLower(c.Service)
	name := strings.ToLower(c.Name)
	return strings.Contains(svc, "init") || strings.Contains(name, "init") || strings.HasSuffix(svc, "-init")
}

func betterPrimary(cur *Container, next *Container) bool {
	if next == nil {
		return false
	}
	if cur == nil {
		return true
	}
	return primaryRank(*next) < primaryRank(*cur)
}

func primaryRank(c Container) int {
	if isOneShotDone(c) {
		return 90
	}
	if !strings.EqualFold(c.State, "running") {
		return 80
	}
	switch strings.ToLower(c.Service) {
	case "app", "server", "ingest", "immich-server":
		return 0
	case "minio":
		return 2
	}
	if c.Service != "" && c.Name == c.Project {
		return 1
	}
	if strings.Contains(strings.ToLower(c.Service), "postgres") || strings.Contains(strings.ToLower(c.Service), "redis") || strings.Contains(strings.ToLower(c.Service), "db") {
		return 40
	}
	return 10
}

func matchOrphan(container string, order []string, byName map[string]*Deployment) string {
	best := ""
	for _, name := range order {
		if _, ok := byName[name]; !ok {
			continue
		}
		if orphanBelongs(container, name) && len(name) > len(best) {
			best = name
		}
	}
	return best
}

func orphanBelongs(container, stack string) bool {
	if container == stack || strings.HasPrefix(container, stack+"-") {
		return true
	}
	base := strings.TrimSuffix(stack, "-server")
	if base != stack && (container == base || strings.HasPrefix(container, base+"-")) {
		return true
	}
	return false
}

func matchRoute(site string, order []string, byName map[string]*Deployment) string {
	if _, ok := byName[site]; ok {
		return site
	}
	best := ""
	for _, name := range order {
		if routeBelongs(site, name) && len(name) > len(best) {
			best = name
		}
	}
	return best
}

func routeBelongs(site, stack string) bool {
	if site == stack || strings.HasPrefix(site, stack+"-") {
		return true
	}
	base := strings.TrimSuffix(stack, "-server")
	if base != stack && (site == base || strings.HasPrefix(site, base+"-")) {
		return true
	}
	return false
}

func sortContainers(list []Container) {
	sort.SliceStable(list, func(i, j int) bool {
		ri, rj := primaryRank(list[i]), primaryRank(list[j])
		if ri != rj {
			return ri < rj
		}
		return list[i].Name < list[j].Name
	})
}

func sortDeployments(list []Deployment) {
	sort.SliceStable(list, func(i, j int) bool {
		ki, kj := kindRank(list[i].Kind), kindRank(list[j].Kind)
		if ki != kj {
			return ki < kj
		}
		si, sj := statusRank(list[i].Status), statusRank(list[j].Status)
		if si != sj {
			return si < sj
		}
		return list[i].Name < list[j].Name
	})
}

func kindRank(kind string) int {
	switch kind {
	case "platform":
		return 0
	case "app":
		return 1
	case "other":
		return 2
	default:
		return 3
	}
}

func statusRank(status string) int {
	switch status {
	case StatusDegraded:
		return 0
	case StatusStopped:
		return 1
	default:
		return 2
	}
}

func shortImage(image string) string {
	image = strings.TrimSpace(image)
	if image == "" {
		return "—"
	}
	if i := strings.LastIndex(image, "/"); i >= 0 {
		image = image[i+1:]
	}
	return image
}

func formatUptime(started time.Time, now time.Time) string {
	if started.IsZero() {
		return "—"
	}
	d := now.Sub(started)
	if d < 0 {
		d = 0
	}
	switch {
	case d < time.Minute:
		return "<1m"
	case d < time.Hour:
		return strconv.Itoa(int(d.Minutes())) + "m"
	case d < 48*time.Hour:
		return strconv.Itoa(int(d.Hours())) + "h"
	default:
		return strconv.Itoa(int(d.Hours()/24)) + "d"
	}
}

func routeHosts(routes []Route) string {
	if len(routes) == 0 {
		return "—"
	}
	seen := map[string]bool{}
	var hosts []string
	for _, r := range routes {
		if r.Host == "" || seen[r.Host] {
			continue
		}
		seen[r.Host] = true
		hosts = append(hosts, r.Host)
	}
	if len(hosts) == 0 {
		return "—"
	}
	return strings.Join(hosts, ", ")
}

func routeURL(r Route) string {
	host := strings.TrimSpace(r.Host)
	if host == "" {
		return ""
	}
	if strings.HasPrefix(host, ":") {
		return "http://<vm>" + host
	}
	scheme := "https"
	return scheme + "://" + host
}
