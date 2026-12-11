package vm

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/your-org/personal-cloud/cli/internal/ui"
)

// Options selects how a health watch runs.
type Options struct {
	SSH      string
	Interval time.Duration
	Once     bool
	Live     bool
}

// Run samples until the context is cancelled. Live refreshes an alternate
// screen; otherwise it takes two samples and prints one snapshot so rates exist.
func Run(ctx context.Context, col Collector, opt Options) error {
	if opt.Interval <= 0 {
		opt.Interval = 2 * time.Second
	}
	if opt.Once {
		opt.Live = false
	}
	ctx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()

	entered := false
	defer func() {
		if entered {
			fmt.Fprint(ui.Out, "\033[?25h\033[?1049l")
		}
	}()

	var spin *ui.Spinner
	if !opt.Live {
		spin = ui.NewSpinner("Sampling " + opt.SSH + "…").Start()
	}

	var (
		prev    *Sample
		hist    History
		last    *View
		fails   int
		samples int
	)

	for {
		if ctx.Err() != nil {
			if spin != nil {
				spin.Stop()
			}
			return nil
		}
		if opt.Live && !entered {
			spin = ui.NewSpinner("Connecting to " + opt.SSH + "…").Start()
		}

		cur, err := col.Sample(ctx)
		if err != nil {
			if ctx.Err() != nil {
				if spin != nil {
					spin.Stop()
				}
				return nil
			}
			fails++
			if opt.Live && entered && last != nil && fails < 5 {
				v := *last
				v.Warn = err.Error()
				paint(v)
				if !wait(ctx, opt.Interval) {
					return nil
				}
				continue
			}
			if spin != nil {
				spin.Fail("Could not sample %s", opt.SSH)
			}
			return err
		}
		fails = 0
		cur.Taken = time.Now()
		samples++

		if opt.Live && !entered {
			if spin != nil {
				spin.Stop()
			}
			fmt.Fprint(ui.Out, "\033[?1049h\033[?25l")
			entered = true
		}

		mem := cur.MemPct()
		root := cur.RootPct()
		var d Derived
		have := false
		if prev != nil {
			d = Derive(*prev, cur)
			have = d.OK
			if have {
				hist.PushRates(d, mem, root)
			} else {
				hist.PushSample(mem, root)
			}
		} else {
			hist.PushSample(mem, root)
		}

		v := Build(opt, cur, d, have, hist, samples, "")
		snap := v
		last = &snap

		if !opt.Live && prev == nil {
			if spin != nil {
				spin.Update("Measuring rates on %s…", opt.SSH)
			}
			c := cur
			prev = &c
			if !wait(ctx, opt.Interval) {
				if spin != nil {
					spin.Stop()
				}
				return nil
			}
			continue
		}

		if !opt.Live {
			host := cur.Host
			if host == "" {
				host = opt.SSH
			}
			if spin != nil {
				spin.Success("Sampled %s", ui.Bold(host))
			}
			paint(v)
			return nil
		}

		paint(v)
		c := cur
		prev = &c
		if !wait(ctx, opt.Interval) {
			return nil
		}
	}
}

func paint(v View) {
	cols, rows := ui.Size()
	text := Dashboard(v, cols, rows)
	if !v.Live {
		fmt.Fprint(ui.Out, text)
		return
	}
	fmt.Fprint(ui.Out, "\033[H")
	for _, ln := range strings.Split(strings.TrimSuffix(text, "\n"), "\n") {
		fmt.Fprintf(ui.Out, "\033[K%s\n", ln)
	}
	fmt.Fprint(ui.Out, "\033[J")
}

func wait(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}
