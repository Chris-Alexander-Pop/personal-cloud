package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/your-org/personal-cloud/cli/internal/config"
	"github.com/your-org/personal-cloud/cli/internal/ui"
	"github.com/your-org/personal-cloud/cli/internal/vm"
)

func vmUsage() {
	ui.Heading("VM commands")
	type cmd struct{ name, args, desc string }
	cmds := []cmd{
		{"health", "[--once] [--host deploy]", "CPU, memory, disk, network, and disk I/O"},
	}
	w := 0
	for _, c := range cmds {
		if l := len(c.name + " " + c.args); l > w {
			w = l
		}
	}
	for _, c := range cmds {
		label := c.name
		if c.args != "" {
			label += " " + ui.Dim(c.args)
		}
		pad := strings.Repeat(" ", w-len(c.name+" "+c.args))
		fmt.Fprintf(ui.Out, "  %s %s%s  %s\n", ui.Brand("pc vm"), ui.Bold(label), pad, ui.Dim(c.desc))
	}
	ui.NewDetails().
		Add("ssh host", "deploy, or --host, or vm.ssh in ~/.config/pc/config.yaml").
		Add("needs", "SSH config Host, known host key, Linux /proc").
		Render()
	fmt.Fprintln(ui.Out)
}

func vmHealthUsage() {
	ui.Heading("pc vm health")
	ui.Info("Live CPU, memory, disk, network, and disk I/O over SSH.")
	ui.Info("Sparklines cover this watch (up to about an hour).")
	ui.Info("CPU, memory, and disk are 0–100. Network and disk I/O scale to the peak.")
	ui.Heading("Flags")
	flags := [][2]string{
		{"--once", "print one snapshot and exit"},
		{"--host, -H HOST", "SSH config Host (default: vm.ssh, or deploy)"},
		{"--interval, -i DURATION", "time between samples (default 2s, minimum 500ms)"},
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
	ui.Bullet("a terminal refreshes in place; ctrl-c stops")
	ui.Bullet("a pipe, or --once, prints a single snapshot (two samples, so rates exist)")
	fmt.Fprintln(ui.Out)
}

func cmdVM(args []string) error {
	if len(args) == 0 {
		ui.Logo("VM actions over SSH")
		vmUsage()
		return nil
	}
	switch args[0] {
	case "health":
		return cmdVMHealth(args[1:])
	case "help", "-h", "--help":
		ui.Logo("VM actions over SSH")
		vmUsage()
		return nil
	default:
		return fmt.Errorf("unknown vm command %q (try: pc vm health)", args[0])
	}
}

func cmdVMHealth(args []string) error {
	flags, err := vm.ParseHealthArgs(args)
	if err != nil {
		if errors.Is(err, vm.ErrHelp) {
			ui.Logo("VM health")
			vmHealthUsage()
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
	opt := vm.Options{
		SSH:      host,
		Interval: flags.Interval,
		Once:     flags.Once || !ui.Interactive(),
		Live:     ui.Interactive() && !flags.Once,
	}
	return vm.Run(context.Background(), vm.SSHCollector{Host: host}, opt)
}

// vmSSHFromConfig reads vm.ssh when the pc config exists. A missing file is
// not an error: health falls back to the SSH host "deploy".
func vmSSHFromConfig() (string, error) {
	cfg, err := config.Load()
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", nil
		}
		return "", err
	}
	return strings.TrimSpace(cfg.VM.SSH), nil
}
