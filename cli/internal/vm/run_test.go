package vm

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"

	"github.com/your-org/personal-cloud/cli/internal/ui"
)

func TestRunOncePrintsSnapshot(t *testing.T) {
	prevOut := ui.Out
	prevEnabled := ui.Enabled
	var buf bytes.Buffer
	ui.Out = &buf
	ui.Enabled = false
	t.Cleanup(func() {
		ui.Out = prevOut
		ui.Enabled = prevEnabled
	})

	prev, cur := fixturePair()
	err := Run(context.Background(), &fakeCol{samples: []Sample{prev, cur}}, Options{
		SSH:      "deploy",
		Interval: time.Millisecond,
		Once:     true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), "cloud") || !strings.Contains(buf.String(), "eth0") {
		t.Fatalf("snapshot:\n%s", buf.String())
	}
}

type fakeCol struct {
	n       int
	samples []Sample
}

func (f *fakeCol) Sample(ctx context.Context) (Sample, error) {
	if err := ctx.Err(); err != nil {
		return Sample{}, err
	}
	if f.n >= len(f.samples) {
		return Sample{}, context.Canceled
	}
	s := f.samples[f.n]
	f.n++
	return s, nil
}
