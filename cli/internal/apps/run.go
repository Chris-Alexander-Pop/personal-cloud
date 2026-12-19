package apps

import (
	"context"
	"fmt"

	"github.com/your-org/personal-cloud/cli/internal/ui"
)

// Options selects the SSH host and an optional deployment name.
type Options struct {
	SSH  string
	Name string
}

// Run collects the remote inventory and prints either the table or one deployment.
func Run(ctx context.Context, col Collector, opt Options) error {
	sp := ui.NewSpinner("Reading deployments on " + opt.SSH + "…").Start()
	inv, err := col.Collect(ctx)
	if err != nil {
		sp.Fail("Could not list deployments")
		return err
	}
	list := Build(inv)
	if opt.Name != "" {
		d, ok := Find(list, opt.Name)
		if !ok {
			sp.Fail("Unknown deployment")
			return fmt.Errorf("no deployment named %q on %s", opt.Name, inv.Host)
		}
		sp.Success("Fetched %s", ui.Bold(d.Name))
		RenderOne(opt.SSH, inv, d)
		return nil
	}
	sp.Success("Fetched %d deployments", len(list))
	RenderList(opt.SSH, inv, list)
	return nil
}
