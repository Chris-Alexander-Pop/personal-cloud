package ship

import "testing"

func TestParseArgs(t *testing.T) {
	opt, err := ParseArgs([]string{"example-app", "--wait", "--ref", "main", "--private"})
	if err != nil {
		t.Fatal(err)
	}
	if opt.Repo != "example-app" || !opt.Wait || opt.Ref != "main" || !opt.Private {
		t.Fatalf("%+v", opt)
	}

	opt, err = ParseArgs([]string{"--cloudflare", "--local"})
	if err != nil {
		t.Fatal(err)
	}
	if !opt.Cloudflare || !opt.Local || opt.Public || opt.Private {
		t.Fatalf("%+v", opt)
	}

	opt, err = ParseArgs([]string{"--public", "--cloudflare"})
	if err != nil {
		t.Fatal(err)
	}
	if !opt.Public || !opt.Cloudflare {
		t.Fatalf("flags are parsed independently: %+v", opt)
	}

	opt, err = ParseArgs([]string{"--repo=owner/example-app", "--tag=v1"})
	if err != nil {
		t.Fatal(err)
	}
	if opt.Repo != "owner/example-app" || opt.Tag != "v1" {
		t.Fatalf("%+v", opt)
	}

	if _, err := ParseArgs([]string{"--nope"}); err == nil {
		t.Fatal("expected unknown flag")
	}
	if _, err := ParseArgs([]string{"a", "b"}); err == nil {
		t.Fatal("expected extra positional error")
	}
	if _, err := ParseArgs([]string{"--help"}); !IsHelp(err) {
		t.Fatalf("help: %v", err)
	}
}
