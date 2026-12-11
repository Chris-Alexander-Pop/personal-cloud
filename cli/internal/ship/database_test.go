package ship

import (
	"strings"
	"testing"

	"github.com/your-org/personal-cloud/cli/internal/manifest"
)

func TestDatabaseVariablesDefaults(t *testing.T) {
	m := shipManifest(t, "compose:\n  template: with-postgres\n")
	vars := mustDBVars(t, m)
	if vars["DB_IMAGE"] != "postgres:16-alpine" {
		t.Fatalf("image: %s", vars["DB_IMAGE"])
	}
	if vars["DB_SERVICE"] != "postgres" || vars["DB_PORT"] != "5432" || vars["DB_USER"] != "app" || vars["DB_NAME"] != "app" {
		t.Fatalf("%v", vars)
	}
	if vars["DB_DATA_DIR"] != "/var/lib/postgresql/data" {
		t.Fatalf("data dir: %s", vars["DB_DATA_DIR"])
	}
	if vars["DB_HEALTHCHECK"] != "pg_isready -U app" {
		t.Fatalf("health: %s", vars["DB_HEALTHCHECK"])
	}
	if vars["DB_URL_ENV"] != "DATABASE_URL" {
		t.Fatalf("url env: %s", vars["DB_URL_ENV"])
	}
	if vars["DB_URL_TEMPLATE"] != "postgres://app:${POSTGRES_PASSWORD}@postgres:5432/app" {
		t.Fatalf("url: %s", vars["DB_URL_TEMPLATE"])
	}
	if vars["DB_ENV_JSON"] != "" || vars["DB_COMMAND_JSON"] != "" {
		t.Fatalf("expected empty env and command: %v", vars)
	}
}

func TestDatabaseVariablesPGVector(t *testing.T) {
	m := shipManifest(t, `
compose:
  template: with-postgres
  database:
    image: docker.io/pgvector/pgvector:0.8.7-pg18-trixie
    data_dir: /var/lib/postgresql
`)
	vars := mustDBVars(t, m)
	if vars["DB_IMAGE"] != "docker.io/pgvector/pgvector:0.8.7-pg18-trixie" {
		t.Fatalf("image: %s", vars["DB_IMAGE"])
	}
	if vars["DB_DATA_DIR"] != "/var/lib/postgresql" {
		t.Fatalf("data dir: %s", vars["DB_DATA_DIR"])
	}
	if vars["DB_SERVICE"] != "postgres" || vars["DB_USER"] != "app" || vars["DB_NAME"] != "app" || vars["DB_PORT"] != "5432" {
		t.Fatalf("defaults drifted: %v", vars)
	}
	if !strings.Contains(vars["DB_URL_TEMPLATE"], "${POSTGRES_PASSWORD}@postgres:5432/app") {
		t.Fatalf("url: %s", vars["DB_URL_TEMPLATE"])
	}
}

func TestDatabaseVariablesCustomEngines(t *testing.T) {
	maria := shipManifest(t, `
compose:
  template: with-db
  database:
    image: mariadb:11
    port: 3306
    data_dir: /var/lib/mysql
    env:
      MARIADB_AUTO_UPGRADE: "1"
      MARIADB_PASSWORD: ${MARIADB_PASSWORD}
      MARIADB_USER: app
    healthcheck: healthcheck.sh --connect --innodb_initialized
    url_env: ANIMAL_DATABASE_URL
    url_template: mysql://app:${MARIADB_PASSWORD}@db:3306/app
`)
	vars := mustDBVars(t, maria)
	if vars["DB_IMAGE"] != "mariadb:11" || vars["DB_SERVICE"] != "db" || vars["DB_PORT"] != "3306" {
		t.Fatalf("%v", vars)
	}
	if vars["DB_DATA_DIR"] != "/var/lib/mysql" || vars["DB_URL_ENV"] != "ANIMAL_DATABASE_URL" {
		t.Fatalf("%v", vars)
	}
	wantEnv := `{"MARIADB_AUTO_UPGRADE":"1","MARIADB_PASSWORD":"${MARIADB_PASSWORD}","MARIADB_USER":"app"}`
	if vars["DB_ENV_JSON"] != wantEnv {
		t.Fatalf("env json: %s", vars["DB_ENV_JSON"])
	}
	if vars["DB_HEALTHCHECK"] != "healthcheck.sh --connect --innodb_initialized" {
		t.Fatalf("health: %s", vars["DB_HEALTHCHECK"])
	}

	redis := shipManifest(t, `
compose:
  template: with-db
  database:
    image: redis:7-alpine
    port: 6379
    data_dir: /data
    command:
      - redis-server
      - --appendonly
      - "yes"
    url_template: redis://db:6379/0
`)
	got := mustDBVars(t, redis)
	if got["DB_COMMAND_JSON"] != `["redis-server","--appendonly","yes"]` {
		t.Fatalf("command: %s", got["DB_COMMAND_JSON"])
	}
	if got["DB_PORT"] != "6379" || got["DB_DATA_DIR"] != "/data" || got["DB_HEALTHCHECK"] != "" {
		t.Fatalf("%v", got)
	}
	if got["DB_URL_TEMPLATE"] != "redis://db:6379/0" || got["DB_URL_ENV"] != "DATABASE_URL" {
		t.Fatalf("url: %v", got)
	}

	plain := shipManifest(t, "compose:\n  template: default\n")
	empty, err := DatabaseVariables(plain)
	if err != nil {
		t.Fatal(err)
	}
	if len(empty) != 0 {
		t.Fatalf("non-db template should not emit database vars: %v", empty)
	}
}

func shipManifest(t *testing.T, extra string) *manifest.Manifest {
	t.Helper()
	m, err := manifest.Parse([]byte(`name: demo
image: ghcr.io/example/demo
build:
  context: .
  dockerfile: Dockerfile
service:
  container: demo
  port: 8080
route:
  exposure: private
` + extra))
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func mustDBVars(t *testing.T, m *manifest.Manifest) map[string]string {
	t.Helper()
	vars, err := DatabaseVariables(m)
	if err != nil {
		t.Fatal(err)
	}
	return vars
}
