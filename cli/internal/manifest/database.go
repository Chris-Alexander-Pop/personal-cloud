package manifest

import (
	"fmt"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"
)

// Database is an optional database sidecar for with-postgres and with-db.
// Host ports are not a field: the container stays on the app internal network.
//
// service is the compose service name. db is the database name inside the
// engine. name is an alias: it sets db when service is already set (or when
// db is omitted), and it sets service only when db is already set.
type Database struct {
	Image       string    `yaml:"image"`
	Service     string    `yaml:"service"`
	Name        string    `yaml:"name"`
	Port        int       `yaml:"port"`
	User        string    `yaml:"user"`
	DB          string    `yaml:"db"`
	DataDir     string    `yaml:"data_dir"`
	Env         DBEnv     `yaml:"env"`
	Command     DBCommand `yaml:"command"`
	Healthcheck string    `yaml:"healthcheck"`
	URLEnv      string    `yaml:"url_env"`
	URLTemplate string    `yaml:"url_template"`
}

// DBEnv is a flat string map. Numbers and bools in YAML are accepted as text.
type DBEnv map[string]string

// DBCommand is either a compose exec-form list or a single shell-form string.
type DBCommand struct {
	Shell bool
	Args  []string
}

var databaseFields = map[string]struct{}{
	"image":        {},
	"service":      {},
	"name":         {},
	"port":         {},
	"user":         {},
	"db":           {},
	"data_dir":     {},
	"env":          {},
	"command":      {},
	"healthcheck":  {},
	"url_env":      {},
	"url_template": {},
}

func (d *Database) UnmarshalYAML(value *yaml.Node) error {
	if value.Kind != yaml.MappingNode {
		return fmt.Errorf("database must be a map")
	}
	seen := map[string]struct{}{}
	for i := 0; i < len(value.Content); i += 2 {
		key := value.Content[i]
		if key.Kind != yaml.ScalarNode {
			return fmt.Errorf("database field name must be a string")
		}
		if _, dup := seen[key.Value]; dup {
			return fmt.Errorf("duplicate database field %q", key.Value)
		}
		seen[key.Value] = struct{}{}
		if _, ok := databaseFields[key.Value]; !ok {
			if key.Value == "ports" || key.Value == "expose" || key.Value == "network_mode" {
				return fmt.Errorf("database.%s is not allowed: the database stays on the internal network and publishes no host port", key.Value)
			}
			return fmt.Errorf("unknown database field %q", key.Value)
		}
	}
	type alias Database
	var decoded alias
	if err := value.Decode(&decoded); err != nil {
		return err
	}
	*d = Database(decoded)
	return nil
}

func (e *DBEnv) UnmarshalYAML(value *yaml.Node) error {
	if value.Kind == yaml.ScalarNode && value.Tag == "!!null" {
		return nil
	}
	if value.Kind != yaml.MappingNode {
		return fmt.Errorf("database.env must be a map")
	}
	out := DBEnv{}
	for i := 0; i < len(value.Content); i += 2 {
		k := value.Content[i]
		v := value.Content[i+1]
		if k.Kind != yaml.ScalarNode || v.Kind != yaml.ScalarNode {
			return fmt.Errorf("database.env %q must be a scalar", k.Value)
		}
		if _, dup := out[k.Value]; dup {
			return fmt.Errorf("duplicate database.env key %q", k.Value)
		}
		out[k.Value] = v.Value
	}
	*e = out
	return nil
}

func (c *DBCommand) UnmarshalYAML(value *yaml.Node) error {
	switch value.Kind {
	case yaml.ScalarNode:
		if value.Tag == "!!null" || value.Value == "" {
			return nil
		}
		c.Shell = true
		c.Args = []string{value.Value}
	case yaml.SequenceNode:
		var items []string
		if err := value.Decode(&items); err != nil {
			return fmt.Errorf("database.command must be a list of strings: %w", err)
		}
		c.Shell = false
		c.Args = items
	default:
		return fmt.Errorf("database.command must be a string or list")
	}
	return nil
}

func (d Database) isZero() bool {
	return d.Image == "" && d.Service == "" && d.Name == "" && d.Port == 0 &&
		d.User == "" && d.DB == "" && d.DataDir == "" && len(d.Env) == 0 &&
		len(d.Command.Args) == 0 && d.Healthcheck == "" && d.URLEnv == "" &&
		d.URLTemplate == ""
}

func (m *Manifest) effectiveDatabase() (Database, error) {
	top := m.Database
	nested := m.Compose.Database
	if !top.isZero() && !nested.isZero() {
		return Database{}, fmt.Errorf("set only one of database and compose.database")
	}
	if !nested.isZero() {
		return nested, nil
	}
	return top, nil
}

// ResolveDatabase applies template defaults and checks the sidecar.
// A manifest that does not use a database template returns a zero Database.
func (m *Manifest) ResolveDatabase() (Database, error) {
	d, err := m.effectiveDatabase()
	if err != nil {
		return Database{}, err
	}
	tmpl := m.Compose.Template
	if tmpl != "with-postgres" && tmpl != "with-db" {
		if !d.isZero() {
			return Database{}, fmt.Errorf("database config requires compose.template with-postgres or with-db")
		}
		return Database{}, nil
	}
	if err := d.resolveNames(); err != nil {
		return Database{}, err
	}
	if err := d.applyDefaults(tmpl); err != nil {
		return Database{}, err
	}
	if err := d.validate(tmpl); err != nil {
		return Database{}, err
	}
	return d, nil
}

func (d *Database) resolveNames() error {
	switch {
	case d.Service != "" && d.DB != "":
		if d.Name != "" && d.Name != d.DB && d.Name != d.Service {
			return fmt.Errorf("database.name %q conflicts with database.service and database.db", d.Name)
		}
	case d.Service != "" && d.DB == "":
		if d.Name != "" {
			d.DB = d.Name
		}
	case d.Service == "" && d.DB != "":
		if d.Name != "" {
			d.Service = d.Name
		}
	default:
		if d.Name != "" {
			d.DB = d.Name
		}
	}
	d.Name = ""
	return nil
}

func (d *Database) applyDefaults(tmpl string) error {
	switch tmpl {
	case "with-postgres":
		if d.Image == "" {
			d.Image = "postgres:16-alpine"
		}
		if d.Service == "" {
			d.Service = "postgres"
		}
		if d.Port == 0 {
			d.Port = 5432
		}
		if d.User == "" {
			d.User = "app"
		}
		if d.DB == "" {
			d.DB = "app"
		}
		if d.DataDir == "" {
			d.DataDir = "/var/lib/postgresql/data"
		}
		if d.Healthcheck == "" {
			d.Healthcheck = "pg_isready -U " + d.User
		}
		if d.URLEnv == "" {
			d.URLEnv = "DATABASE_URL"
		}
		if d.URLTemplate == "" {
			d.URLTemplate = fmt.Sprintf("postgres://%s:${POSTGRES_PASSWORD}@%s:%d/%s", d.User, d.Service, d.Port, d.DB)
		}
	case "with-db":
		if d.Image == "" {
			return fmt.Errorf("database.image is required for compose.template with-db")
		}
		if d.Service == "" {
			d.Service = "db"
		}
		if d.User == "" {
			d.User = "app"
		}
		if d.DB == "" {
			d.DB = "app"
		}
		if d.DataDir == "" {
			d.DataDir = "/var/lib/postgresql/data"
		}
		if d.URLTemplate != "" && d.URLEnv == "" {
			d.URLEnv = "DATABASE_URL"
		}
		if d.URLEnv != "" && d.URLTemplate == "" {
			return fmt.Errorf("database.url_template is required when database.url_env is set")
		}
	}
	return nil
}

func (d Database) validate(tmpl string) error {
	if err := validImageRef(d.Image); err != nil {
		return fmt.Errorf("database.image: %w", err)
	}
	if err := validServiceName(d.Service); err != nil {
		return fmt.Errorf("database.service: %w", err)
	}
	if d.Port < 0 || d.Port > 65535 || (tmpl == "with-postgres" && d.Port == 0) {
		return fmt.Errorf("database.port must be 1-65535, got %d", d.Port)
	}
	if err := validIdent("database.user", d.User); err != nil {
		return err
	}
	if err := validIdent("database.db", d.DB); err != nil {
		return err
	}
	if err := validDataDir(d.DataDir); err != nil {
		return fmt.Errorf("database.data_dir: %w", err)
	}
	if d.Healthcheck != "" {
		if err := validHealthcheck(d.Healthcheck); err != nil {
			return fmt.Errorf("database.healthcheck: %w", err)
		}
	} else if tmpl == "with-postgres" {
		return fmt.Errorf("database.healthcheck is required for with-postgres")
	}
	if d.URLEnv != "" {
		if err := validEnvKey(d.URLEnv); err != nil {
			return fmt.Errorf("database.url_env: %w", err)
		}
	}
	if d.URLTemplate != "" {
		if strings.Contains(d.URLTemplate, " ") {
			return fmt.Errorf("database.url_template cannot contain spaces")
		}
		if err := validInterpolated("database.url_template", d.URLTemplate, false); err != nil {
			return err
		}
	}
	for key, val := range d.Env {
		if err := validEnvKey(key); err != nil {
			return fmt.Errorf("database.env key: %w", err)
		}
		if tmpl == "with-postgres" && (key == "POSTGRES_USER" || key == "POSTGRES_PASSWORD" || key == "POSTGRES_DB") {
			return fmt.Errorf("database.env %q duplicates a with-postgres setting; set database.user or database.db instead", key)
		}
		if err := validInterpolated("database.env "+key, val, true); err != nil {
			return err
		}
	}
	if err := d.Command.validate(); err != nil {
		return err
	}
	return nil
}

func (c DBCommand) validate() error {
	if len(c.Args) == 0 {
		return nil
	}
	if c.Shell {
		if len(c.Args) != 1 {
			return fmt.Errorf("database.command string form takes one value")
		}
		if err := validCommand(c.Args[0], true); err != nil {
			return fmt.Errorf("database.command: %w", err)
		}
		return nil
	}
	for _, arg := range c.Args {
		if err := validCommand(arg, false); err != nil {
			return fmt.Errorf("database.command: %w", err)
		}
	}
	return nil
}

// Variables is the flat set render-app.sh reads. Empty means "unset" for
// optional fields. The URL template still contains ${POSTGRES_PASSWORD};
// the renderer substitutes that from the app env file.
func (d Database) Variables() map[string]string {
	port := ""
	if d.Port > 0 {
		port = fmt.Sprintf("%d", d.Port)
	}
	return map[string]string{
		"DB_IMAGE":        d.Image,
		"DB_SERVICE":      d.Service,
		"DB_PORT":         port,
		"DB_USER":         d.User,
		"DB_NAME":         d.DB,
		"DB_DATA_DIR":     d.DataDir,
		"DB_ENV_JSON":     marshalEnv(d.Env),
		"DB_COMMAND_JSON": d.Command.JSON(),
		"DB_HEALTHCHECK":  d.Healthcheck,
		"DB_URL_ENV":      d.URLEnv,
		"DB_URL_TEMPLATE": d.URLTemplate,
	}
}

func (c DBCommand) JSON() string {
	if len(c.Args) == 0 {
		return ""
	}
	if c.Shell {
		return jsonQuote(c.Args[0])
	}
	var b strings.Builder
	b.WriteByte('[')
	for i, arg := range c.Args {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString(jsonQuote(arg))
	}
	b.WriteByte(']')
	return b.String()
}

func marshalEnv(env map[string]string) string {
	if len(env) == 0 {
		return ""
	}
	keys := make([]string, 0, len(env))
	for k := range env {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	var b strings.Builder
	b.WriteByte('{')
	for i, k := range keys {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString(jsonQuote(k))
		b.WriteByte(':')
		b.WriteString(jsonQuote(env[k]))
	}
	b.WriteByte('}')
	return b.String()
}

func jsonQuote(s string) string {
	return `"` + s + `"`
}
