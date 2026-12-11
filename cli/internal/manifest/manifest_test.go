package manifest

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadAndValidate(t *testing.T) {
	dir := t.TempDir()
	df := filepath.Join(dir, "Dockerfile")
	if err := os.WriteFile(df, []byte("FROM alpine\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	ctx := filepath.Join(dir, "src")
	if err := os.MkdirAll(ctx, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, FileName)
	yml := `name: demo
image: ghcr.io/example/demo
build:
  context: src
  dockerfile: Dockerfile
service:
  container: demo
  port: 8080
route:
  exposure: public
  host: demo.example.com
`
	if err := os.WriteFile(path, []byte(yml), 0o644); err != nil {
		t.Fatal(err)
	}
	m, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Validate(dir); err != nil {
		t.Fatal(err)
	}
	if m.PrivateHost("ts.net") != "demo.ts.net" {
		t.Fatalf("private host: %s", m.PrivateHost("ts.net"))
	}
}

func TestParseAndValidateRemote(t *testing.T) {
	m, err := Parse([]byte(`name: example-app
image: ghcr.io/example/example-app
build:
  context: .
  dockerfile: Dockerfile
service:
  container: example-app
  port: 8040
route:
  exposure: private
compose:
  template: with-music-stack
`))
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Validate(""); err != nil {
		t.Fatal(err)
	}
	gitServer, err := Parse([]byte(`name: example-app
image: ghcr.io/example/example-app
build:
  context: .
  dockerfile: Dockerfile
service:
  container: example-app
  port: 3000
  health_path: /api/healthz
route:
  exposure: private
compose:
  template: with-git-server
`))
	if err != nil {
		t.Fatal(err)
	}
	if err := gitServer.Validate(""); err != nil {
		t.Fatal(err)
	}
	if _, err := Parse([]byte("   \n")); err == nil {
		t.Fatal("expected empty manifest error")
	}
}

func TestCloudflareRoute(t *testing.T) {
	ok, err := Parse([]byte(`name: relay
image: ghcr.io/example/relay
build:
  context: .
  dockerfile: Dockerfile
service:
  container: relay
  port: 8790
route:
  exposure: cloudflare
  host: api.example.com
  origin: http2
compose:
  template: with-data-volume
`))
	if err != nil {
		t.Fatal(err)
	}
	if ok.Route.Host != "api.example.com" || ok.Route.Origin != "http2" {
		t.Fatalf("normalized route: %+v", ok.Route)
	}
	if err := ok.Validate(""); err != nil {
		t.Fatal(err)
	}
	if err := ok.ValidateForExposure("private"); err == nil {
		t.Fatal("http2 origin must not ride a private route")
	}

	blocked := *ok
	blocked.Compose.Template = "host-network"
	if err := blocked.ValidateForExposure("cloudflare"); err == nil {
		t.Fatal("host-network template must stay off the tunnel")
	}

	wildcard := *ok
	wildcard.Route.Host = "*.example.com"
	if err := wildcard.ValidateForExposure("cloudflare"); err == nil {
		t.Fatal("wildcard host must be rejected")
	}

	if err := ok.ValidateForExposure("nope"); err == nil {
		t.Fatal("expected unknown exposure error")
	}
}

func TestDatabaseDefaults(t *testing.T) {
	m := parseDB(t, "compose:\n  template: with-postgres\n")
	if err := m.Validate(""); err != nil {
		t.Fatal(err)
	}
	db, err := m.ResolveDatabase()
	if err != nil {
		t.Fatal(err)
	}
	if db.Image != "postgres:16-alpine" || db.Service != "postgres" || db.Port != 5432 || db.User != "app" || db.DB != "app" {
		t.Fatalf("defaults: %+v", db)
	}
	if db.DataDir != "/var/lib/postgresql/data" {
		t.Fatalf("data dir: %s", db.DataDir)
	}
	if db.Healthcheck != "pg_isready -U app" || db.URLEnv != "DATABASE_URL" {
		t.Fatalf("health/url: %+v", db)
	}
	if db.URLTemplate != "postgres://app:${POSTGRES_PASSWORD}@postgres:5432/app" {
		t.Fatalf("url: %s", db.URLTemplate)
	}
	if db.Command.JSON() != "" || len(db.Env) != 0 {
		t.Fatalf("expected no command or extra env: %+v", db)
	}
}

func TestDatabasePGVector(t *testing.T) {
	const digest = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	m := parseDB(t, `
route:
  exposure: cloudflare
  host: demo.example.com
compose:
  template: with-postgres
  database:
    image: docker.io/pgvector/pgvector:0.8.7-pg18-trixie@sha256:`+digest+`
    data_dir: /var/lib/postgresql
`)
	if err := m.Validate(""); err != nil {
		t.Fatal(err)
	}
	if err := m.ValidateForExposure("cloudflare"); err != nil {
		t.Fatal(err)
	}
	db, err := m.ResolveDatabase()
	if err != nil {
		t.Fatal(err)
	}
	if db.Image != "docker.io/pgvector/pgvector:0.8.7-pg18-trixie@sha256:"+digest {
		t.Fatalf("image: %s", db.Image)
	}
	if db.DataDir != "/var/lib/postgresql" {
		t.Fatalf("data dir: %s", db.DataDir)
	}
	if db.Service != "postgres" || db.User != "app" || db.DB != "app" || db.Port != 5432 {
		t.Fatalf("other defaults changed: %+v", db)
	}
	if db.Healthcheck != "pg_isready -U app" {
		t.Fatalf("health: %s", db.Healthcheck)
	}
}

func TestDatabaseCustomEngines(t *testing.T) {
	maria := parseDB(t, `
route:
  exposure: public
  host: demo.example.com
compose:
  template: with-db
  database:
    image: mariadb:11
    port: 3306
    data_dir: /var/lib/mysql
    user: app
    db: demo
    env:
      MARIADB_AUTO_UPGRADE: "1"
      MARIADB_DATABASE: demo
      MARIADB_PASSWORD: ${MARIADB_PASSWORD}
      MARIADB_USER: app
    healthcheck: healthcheck.sh --connect --innodb_initialized
    url_env: ANIMAL_DATABASE_URL
    url_template: mysql://app:${MARIADB_PASSWORD}@db:3306/demo
`)
	if err := maria.Validate(""); err != nil {
		t.Fatal(err)
	}
	if err := maria.ValidateForExposure("public"); err != nil {
		t.Fatal(err)
	}
	db, err := maria.ResolveDatabase()
	if err != nil {
		t.Fatal(err)
	}
	if db.Service != "db" || db.Port != 3306 || db.DataDir != "/var/lib/mysql" || db.DB != "demo" {
		t.Fatalf("mariadb: %+v", db)
	}
	if db.URLEnv != "ANIMAL_DATABASE_URL" {
		t.Fatalf("url env: %s", db.URLEnv)
	}
	if db.Env["MARIADB_AUTO_UPGRADE"] != "1" || db.Env["MARIADB_PASSWORD"] != "${MARIADB_PASSWORD}" {
		t.Fatalf("env: %+v", db.Env)
	}

	redis := parseDB(t, `
compose:
  template: with-db
  database:
    image: redis:7-alpine
    service: cache
    port: 6379
    data_dir: /data
    command:
      - redis-server
      - --appendonly
      - "yes"
    url_template: redis://cache:6379/0
`)
	if err := redis.Validate(""); err != nil {
		t.Fatal(err)
	}
	if err := redis.ValidateForExposure("private"); err != nil {
		t.Fatal(err)
	}
	spec, err := redis.ResolveDatabase()
	if err != nil {
		t.Fatal(err)
	}
	if spec.Service != "cache" || spec.DataDir != "/data" || spec.Port != 6379 || spec.Healthcheck != "" {
		t.Fatalf("redis: %+v", spec)
	}
	if spec.URLEnv != "DATABASE_URL" || spec.URLTemplate != "redis://cache:6379/0" {
		t.Fatalf("redis url: %+v", spec)
	}
	if spec.Command.Shell || spec.Command.JSON() != `["redis-server","--appendonly","yes"]` {
		t.Fatalf("command: %+v %s", spec.Command, spec.Command.JSON())
	}

	top := parseDB(t, `
database:
  image: valkey/valkey:8
  name: session
  data_dir: /data
compose:
  template: with-db
`)
	if err := top.Validate(""); err != nil {
		t.Fatal(err)
	}
	got, err := top.ResolveDatabase()
	if err != nil {
		t.Fatal(err)
	}
	if got.Image != "valkey/valkey:8" || got.DB != "session" || got.Service != "db" {
		t.Fatalf("top-level name alias: %+v", got)
	}

	shellCmd := parseDB(t, `
compose:
  template: with-postgres
  database:
    command: postgres -c max_connections=200
`)
	cmd, err := shellCmd.ResolveDatabase()
	if err != nil {
		t.Fatal(err)
	}
	if !cmd.Command.Shell || cmd.Command.JSON() != `"postgres -c max_connections=200"` {
		t.Fatalf("shell command: %+v", cmd.Command)
	}
}

func TestDatabaseCloudflareAllowlist(t *testing.T) {
	for _, tmpl := range []string{"with-postgres", "with-db"} {
		body := "route:\n  exposure: cloudflare\n  host: notes.example.com\ncompose:\n  template: " + tmpl + "\n"
		if tmpl == "with-db" {
			body += "  database:\n    image: postgres:16-alpine\n"
		}
		m := parseDB(t, body)
		if err := m.Validate(""); err != nil {
			t.Fatalf("%s: %v", tmpl, err)
		}
		if err := m.ValidateForExposure("cloudflare"); err != nil {
			t.Fatalf("%s cloudflare: %v", tmpl, err)
		}
		if err := m.ValidateForExposure("public"); err != nil {
			t.Fatalf("%s public: %v", tmpl, err)
		}
		if err := m.ValidateForExposure("private"); err != nil {
			t.Fatalf("%s private: %v", tmpl, err)
		}
	}
}

func TestDatabaseRejected(t *testing.T) {
	if _, err := Parse([]byte(dbManifest("compose:\n  template: with-postgres\n  database:\n    ports:\n      - \"5432:5432\"\n"))); err == nil {
		t.Fatal("host port publish must be rejected")
	}
	if _, err := Parse([]byte(dbManifest("compose:\n  template: with-db\n  database:\n    image: redis:7-alpine\n    network_mode: host\n"))); err == nil {
		t.Fatal("host network mode must be rejected")
	}

	cases := []string{
		"compose:\n  template: with-db\n",
		"compose:\n  template: default\n  database:\n    image: postgres:16-alpine\n",
		"compose:\n  template: with-postgres\n  database:\n    image: \"postgres:16\\nalpine\"\n",
		"compose:\n  template: with-postgres\n  database:\n    image: Postgres:16\n",
		"compose:\n  template: with-db\n  database:\n    image: mariadb:11\n    data_dir: var/lib/mysql\n",
		"compose:\n  template: with-db\n  database:\n    image: mariadb:11\n    data_dir: /var/lib/../../etc\n",
		"compose:\n  template: with-db\n  database:\n    image: redis:7-alpine\n    command: [\"sh\", \"-c\", \"rm -rf /\"]\n",
		"compose:\n  template: with-postgres\n  database:\n    healthcheck: \"pg_isready; rm -rf /\"\n",
		"compose:\n  template: with-db\n  database:\n    image: mariadb:11\n    env:\n      BAD: \"$(reboot)\"\n",
		"compose:\n  template: with-postgres\n  database:\n    service: server\n",
		"database:\n  image: redis:7-alpine\ncompose:\n  template: with-db\n  database:\n    image: mariadb:11\n",
		"compose:\n  template: with-postgres\n  database:\n    service: postgres\n    db: app\n    name: other\n",
		"compose:\n  template: with-db\n  database:\n    image: mariadb:11\n    port: 70000\n",
		"compose:\n  template: with-postgres\n  database:\n    env:\n      POSTGRES_PASSWORD: injected\n",
	}
	for _, extra := range cases {
		m, err := Parse([]byte(dbManifest(extra)))
		if err != nil {
			continue
		}
		if err := m.Validate(""); err == nil {
			t.Fatalf("expected rejection for:\n%s", extra)
		}
	}
}

func parseDB(t *testing.T, extra string) *Manifest {
	t.Helper()
	m, err := Parse([]byte(dbManifest(extra)))
	if err != nil {
		t.Fatalf("parse: %v\n%s", err, extra)
	}
	return m
}

func dbManifest(extra string) string {
	head := `name: demo
image: ghcr.io/example/demo
build:
  context: .
  dockerfile: Dockerfile
service:
  container: demo
  port: 8080
`
	if !strings.Contains(extra, "route:") {
		head += "route:\n  exposure: private\n"
	}
	return head + extra
}
