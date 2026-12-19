package main

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/your-org/personal-cloud/cli/internal/apps"
	"github.com/your-org/personal-cloud/cli/internal/ui"
	"github.com/your-org/personal-cloud/cli/internal/vm"
)

func appsUsage() {
	ui.Heading("pc apps")
	ui.Info("List every deployment on the VM: platform, apps, and other compose stacks.")
	ui.Info("Status comes from Docker over SSH. No Woodpecker token.")
	ui.Heading("Flags")
	flags := [][2]string{
		{"--host, -H HOST", "SSH config Host (default: vm.ssh, or deploy)"},
	}
	fw := 0
	for _, f := range flags {
		if len(f[0]) > fw {
			fw = len(f[0])
		}
	}
	for _, f := range flags {
		pad := strings.Repeat(" ", fw-len(f[0]))
		fmt.Fprintf(ui.Out, "  %s %s%s  %s\n", ui.Gray("·"), ui.Cyan(f[0]), pad, ui.Dim(f[1]))
	}
	ui.Heading("Notes")
	ui.Bullet("pc apps            table of name, status, health, containers, uptime, route")
	ui.Bullet("pc apps <name>     one deployment and its containers")
	ui.Bullet("degraded means a container is unhealthy, stopped, or only partly up")
	ui.Bullet("successful init jobs that exited 0 do not count against a stack")
	fmt.Fprintln(ui.Out)
}

func cmdApps(args []string) error {
	flags, err := apps.ParseArgs(args)
	if err != nil {
		if errors.Is(err, apps.ErrHelp) {
			ui.Logo("deployments on the VM")
			appsUsage()
			return nil
		}
		return err
	}
	configured, err := vmSSHFromConfig()
	if err != nil {
		return err
	}
	host, err := vm.SSHHost(flags.Host, configured)
	if err != nil {
		return err
	}
	return apps.Run(context.Background(), apps.SSHCollector{Host: host}, apps.Options{
		SSH:  host,
		Name: flags.Name,
	})
}
