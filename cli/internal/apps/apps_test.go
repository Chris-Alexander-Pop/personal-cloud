package apps

import (
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/your-org/personal-cloud/cli/internal/ui"
)

func TestParseArgs(t *testing.T) {
	f, err := ParseArgs([]string{"--host", "deploy", "gvl"})
	if err != nil {
		t.Fatal(err)
	}
	if f.Host != "deploy" || f.Name != "gvl" {
		t.Fatalf("%+v", f)
	}
	if _, err := ParseArgs([]string{"--help"}); err != ErrHelp {
		t.Fatalf("help: %v", err)
	}
	if _, err := ParseArgs([]string{"../etc"}); err == nil {
		t.Fatal("expected unsafe name to fail")
	}
}

func TestParseAndBuild(t *testing.T) {
	inv, err := Parse(fixtureInventory())
	if err != nil {
		t.Fatal(err)
	}
	if inv.Host != "cloud" {
		t.Fatalf("host %q", inv.Host)
	}
	if len(inv.Containers) != 11 {
		t.Fatalf("containers %d", len(inv.Containers))
	}
	list := Build(inv)
	got := map[string]Deployment{}
	for _, d := range list {
		got[d.Name] = d
	}

	platform := got["platform"]
	if platform.Status != StatusRunning || platform.Kind != "platform" {
		t.Fatalf("platform %+v", platform)
	}

	storage := got["storage"]
	if storage.Status != StatusRunning || storage.Live != 1 || storage.Running != 1 {
		t.Fatalf("storage should ignore init exit 0: %+v", storage)
	}

	gvl := got["gvl"]
	if gvl.Status != StatusDegraded || gvl.Health != "unhealthy" {
		t.Fatalf("gvl %+v", gvl)
	}
	if routeHosts(gvl.Routes) != "gvl.example.ts.net" {
		t.Fatalf("gvl routes %+v", gvl.Routes)
	}

	example := got["example-app"]
	if example.Status != StatusStopped {
		t.Fatalf("example-app %+v", example)
	}

	third := got["third-eye"]
	if third.Running != 3 {
		t.Fatalf("third-eye should include running edge sidecar: %+v", third)
	}

	lockin := got["lock-in-server"]
	if lockin.Status != StatusRunning {
		t.Fatalf("exited orphan must not degrade lock-in: %+v", lockin)
	}
	if routeHosts(lockin.Routes) != "lockin.example.com" {
		t.Fatalf("lock-in routes %+v", lockin.Routes)
	}
	git := got["private-git"]
	if routeHosts(git.Routes) != "private-git.example.ts.net" {
		t.Fatalf("private-git routes %+v", git.Routes)
	}

	other := got["deploy"]
	if other.Kind != "other" || other.Status != StatusRunning {
		t.Fatalf("other %+v", other)
	}

	if list[0].Name != "platform" {
		t.Fatalf("platform should sort first, got %s", list[0].Name)
	}
}

func TestCollectScriptSyntax(t *testing.T) {
	cmd := exec.Command("bash", "-n")
	cmd.Stdin = strings.NewReader(collectScript)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("collect script: %v\n%s", err, out)
	}
}

func TestCollectScriptCaddyHosts(t *testing.T) {
	root := t.TempDir()
	sites := root + "/platform/caddy/sites"
	if err := os.MkdirAll(sites, 0o755); err != nil {
		t.Fatal(err)
	}
	caddy := `# private-git — git smart HTTP
private-git.example.ts.net {
	tls internal
	request_body {
		max_size 0
	}
	reverse_proxy private-git:3000 {
		flush_interval -1
		transport http {
			read_timeout 0
			write_timeout 0
		}
	}
}
`
	if err := os.WriteFile(sites+"/private-git.caddy", []byte(caddy), 0o644); err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	stub := `#!/bin/sh
if [ "$1" = compose ]; then
  if [ "$2" = version ]; then exit 0; fi
  if [ "$2" = ls ]; then echo '[]'; exit 0; fi
fi
if [ "$1" = ps ]; then exit 0; fi
exit 0
`
	if err := os.WriteFile(bin+"/docker", []byte(stub), 0o755); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("bash", "-s")
	cmd.Stdin = strings.NewReader(collectScript)
	cmd.Env = append(os.Environ(), "PC_ROOT="+root, "PATH="+bin+":"+os.Getenv("PATH"))
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("collect: %v\n%s", err, out)
	}
	got := string(out)
	if !strings.Contains(got, "route|private-git|private-git.example.ts.net|private") {
		t.Fatalf("missing host route:\n%s", got)
	}
	for _, bad := range []string{"request_body", "reverse_proxy", "transport http"} {
		if strings.Contains(got, "route|private-git|"+bad) {
			t.Fatalf("nested caddy block treated as host %q:\n%s", bad, got)
		}
	}
}

func TestFindUnknown(t *testing.T) {
	if _, ok := Find(nil, "missing"); ok {
		t.Fatal("expected missing")
	}
}

func TestRenderListPlain(t *testing.T) {
	inv, err := Parse(fixtureInventory())
	if err != nil {
		t.Fatal(err)
	}
	prevOut := ui.Out
	prevEnabled := ui.Enabled
	ui.Enabled = false
	var b strings.Builder
	ui.Out = &b
	t.Cleanup(func() {
		ui.Out = prevOut
		ui.Enabled = prevEnabled
	})
	RenderList("deploy", inv, Build(inv))
	out := b.String()
	for _, want := range []string{"platform", "gvl", "degraded", "unhealthy", "example-app", "stopped", "storage"} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q in\n%s", want, out)
		}
	}
}

func fixtureInventory() string {
	started := time.Now().Add(-11 * 24 * time.Hour).UTC().Format(time.RFC3339)
	return strings.Join([]string{
		"host|cloud",
		"stack|platform|platform|/opt/personal-cloud/platform/docker-compose.yml",
		"stack|gvl|app|/opt/personal-cloud/apps/gvl/compose.yaml",
		"stack|storage|app|/opt/personal-cloud/apps/storage/compose.yaml",
		"stack|example-app|app|/opt/personal-cloud/apps/example-app/compose.yaml",
		"stack|third-eye|app|/opt/personal-cloud/apps/third-eye/compose.yaml",
		"stack|lock-in-server|app|/opt/personal-cloud/apps/lock-in-server/compose.yaml",
		"stack|private-git|app|/opt/personal-cloud/apps/private-git/compose.yaml",
		"route|gvl|gvl.example.ts.net|private",
		"route|lock-in-server|lockin.example.com|public",
		"route|private-git|private-git.example.ts.net|private",
		`composels|[{"Name":"platform","Status":"running(1)","ConfigFiles":"/opt/personal-cloud/platform/docker-compose.yml"},{"Name":"gvl","Status":"running(1)","ConfigFiles":"/opt/personal-cloud/apps/gvl/compose.yaml"},{"Name":"storage","Status":"exited(1), running(1)","ConfigFiles":"/opt/personal-cloud/apps/storage/compose.yaml"},{"Name":"third-eye","Status":"running(2)","ConfigFiles":"/opt/personal-cloud/apps/third-eye/compose.yaml"},{"Name":"lock-in-server","Status":"running(1)","ConfigFiles":"/opt/personal-cloud/apps/lock-in-server/compose.yaml"},{"Name":"deploy","Status":"running(1)","ConfigFiles":"/home/deploy/co/deploy/compose.yaml"}]`,
		"ctr|caddy|platform|caddy|running|none|caddy:2-alpine|" + started + "|0|0",
		"ctr|gvl|gvl|app|running|unhealthy|ghcr.io/example/gvl:dev-abc|" + started + "|0|0",
		"ctr|storage-minio|storage|minio|running|none|minio/minio:latest|" + started + "|0|0",
		"ctr|storage-minio-init-1|storage|minio-init|exited|none|minio/mc:latest|" + started + "|0|0",
		"ctr|third-eye|third-eye|app|running|healthy|ghcr.io/example/third-eye:latest|" + started + "|0|0",
		"ctr|third-eye-minio|third-eye|minio|running|none|minio/minio:latest|" + started + "|0|0",
		"ctr|third-eye-edge|||running|none|caddy:2-alpine|" + started + "|0|0",
		"ctr|lock-in-server|lock-in-server|app|running|healthy|ghcr.io/example/lock-in-server:dev|" + started + "|0|0",
		"ctr|private-git|private-git|app|running|healthy|ghcr.io/example/private-git:dev|" + started + "|0|0",
		"ctr|lock-in-edge|||exited|none|caddy:2-alpine|" + started + "|0|0",
		"ctr|deploy-co-1|deploy|co|running|none|deploy-co|" + started + "|0|0",
		"ports|gvl|",
		"ports|third-eye-edge|0.0.0.0:8010->8010/tcp",
	}, "\n")
}
