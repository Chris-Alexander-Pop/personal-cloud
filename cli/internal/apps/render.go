package apps

import (
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/your-org/personal-cloud/cli/internal/ui"
)

// RenderList prints the deployment table.
func RenderList(sshHost string, inv Inventory, list []Deployment) {
	ui.Logo("deployments on " + inv.Host)
	ui.Heading("Deployments")
	if len(list) == 0 {
		ui.Info("no compose stacks or containers found")
		fmt.Fprintln(ui.Out)
		return
	}

	now := inv.Taken
	if now.IsZero() {
		now = time.Now()
	}
	cols, _ := ui.Size()
	showImage := cols >= 110
	showRoute := cols >= 72

	rows := make([][]string, 0, len(list)+1)
	header := []string{"NAME", "STATUS", "HEALTH", "CTRS", "UP"}
	if showImage {
		header = append(header, "IMAGE")
	}
	if showRoute {
		header = append(header, "ROUTE")
	}
	rows = append(rows, header)

	for _, d := range list {
		row := []string{
			d.Name,
			d.Status,
			healthLabel(d.Health),
			fmt.Sprintf("%d/%d", d.Running, d.Live),
			formatUptime(d.Started, now),
		}
		if showImage {
			row = append(row, shortImage(d.Image))
		}
		if showRoute {
			row = append(row, routeHosts(d.Routes))
		}
		rows = append(rows, row)
	}
	printTable(rows, list)

	sum := Summarize(list)
	ui.Heading("Summary")
	ui.NewDetails().
		Add("ssh", sshHost).
		Add("host", inv.Host).
		Add("running", fmt.Sprintf("%d", sum.Running)).
		Add("degraded", degradedCount(sum.Degraded)).
		Add("stopped", fmt.Sprintf("%d", sum.Stopped)).
		Render()
	fmt.Fprintln(ui.Out)
	ui.Info("pc apps <name> shows containers, image, ports, and routes")
	fmt.Fprintln(ui.Out)
}

// RenderOne prints one deployment and its containers.
func RenderOne(sshHost string, inv Inventory, d Deployment) {
	ui.Logo(d.Name + " on " + inv.Host)
	ui.Heading("Deployment")
	now := inv.Taken
	if now.IsZero() {
		now = time.Now()
	}
	details := ui.NewDetails().
		Add("name", ui.Bold(d.Name)).
		Add("kind", d.Kind).
		Add("status", statusText(d.Status)).
		Add("health", healthText(d.Health)).
		Add("containers", fmt.Sprintf("%d/%d running", d.Running, d.Live)).
		Add("image", d.Image).
		Add("uptime", formatUptime(d.Started, now)).
		Add("compose", d.Compose).
		Add("ssh", sshHost)
	for _, r := range d.Routes {
		label := "route"
		if r.Exposure != "" {
			label = r.Exposure
		}
		details.Add(label, routeURL(r))
	}
	details.Render()

	ui.Heading("Containers")
	if len(d.Containers) == 0 {
		ui.Info("no containers")
		fmt.Fprintln(ui.Out)
		return
	}
	rows := [][]string{{"NAME", "SERVICE", "STATE", "HEALTH", "UP", "IMAGE"}}
	for _, c := range d.Containers {
		up := "—"
		if strings.EqualFold(c.State, "running") {
			up = formatUptime(c.Started, now)
		} else if c.ExitCode != 0 || strings.EqualFold(c.State, "exited") {
			up = fmt.Sprintf("exit %d", c.ExitCode)
		}
		rows = append(rows, []string{
			c.Name,
			dash(c.Service),
			c.State,
			healthLabel(c.Health),
			up,
			shortImage(c.Image),
		})
	}
	printPlainTable(rows)
	for _, c := range d.Containers {
		if strings.TrimSpace(c.Ports) == "" {
			continue
		}
		fmt.Fprintf(ui.Out, "  %s %s  %s\n", ui.Dim(c.Name), ui.Dim("ports"), c.Ports)
	}
	fmt.Fprintln(ui.Out)
}

func printTable(rows [][]string, list []Deployment) {
	widths := columnWidths(rows)
	for i, row := range rows {
		fmt.Fprint(ui.Out, "  ")
		for c, cell := range row {
			text := cell
			if i > 0 {
				switch c {
				case 1:
					text = statusText(list[i-1].Status)
				case 2:
					text = healthText(list[i-1].Health)
				}
			} else {
				text = ui.Dim(cell)
			}
			pad := widths[c] - utf8.RuneCountInString(ui.Strip(text))
			if pad < 0 {
				pad = 0
			}
			fmt.Fprint(ui.Out, text)
			if c < len(row)-1 {
				fmt.Fprint(ui.Out, strings.Repeat(" ", pad+2))
			}
		}
		fmt.Fprintln(ui.Out)
	}
}

func printPlainTable(rows [][]string) {
	widths := columnWidths(rows)
	for i, row := range rows {
		fmt.Fprint(ui.Out, "  ")
		for c, cell := range row {
			text := cell
			if i == 0 {
				text = ui.Dim(cell)
			} else if c == 3 {
				text = healthText(cell)
			}
			pad := widths[c] - utf8.RuneCountInString(ui.Strip(text))
			if pad < 0 {
				pad = 0
			}
			fmt.Fprint(ui.Out, text)
			if c < len(row)-1 {
				fmt.Fprint(ui.Out, strings.Repeat(" ", pad+2))
			}
		}
		fmt.Fprintln(ui.Out)
	}
}

func columnWidths(rows [][]string) []int {
	if len(rows) == 0 {
		return nil
	}
	widths := make([]int, len(rows[0]))
	for _, row := range rows {
		for i, cell := range row {
			w := utf8.RuneCountInString(cell)
			if w > widths[i] {
				widths[i] = w
			}
		}
	}
	return widths
}

func statusText(status string) string {
	switch status {
	case StatusRunning:
		return ui.Green(status)
	case StatusDegraded:
		return ui.Yellow(status)
	case StatusStopped:
		return ui.Gray(status)
	default:
		return status
	}
}

func healthLabel(health string) string {
	switch strings.ToLower(strings.TrimSpace(health)) {
	case "", "none":
		return "—"
	default:
		return health
	}
}

func healthText(health string) string {
	label := healthLabel(health)
	switch strings.ToLower(label) {
	case "healthy":
		return ui.Green(label)
	case "unhealthy":
		return ui.Red(label)
	case "starting":
		return ui.Yellow(label)
	default:
		return ui.Dim(label)
	}
}

func degradedCount(n int) string {
	s := fmt.Sprintf("%d", n)
	if n > 0 {
		return ui.Yellow(s)
	}
	return s
}

func dash(s string) string {
	if strings.TrimSpace(s) == "" {
		return "—"
	}
	return s
}
