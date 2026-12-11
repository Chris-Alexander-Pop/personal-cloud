package ship

import "github.com/your-org/personal-cloud/cli/internal/manifest"

// DatabaseVariables is the Woodpecker environment for the database sidecar.
// Templates that are not with-postgres or with-db contribute nothing.
func DatabaseVariables(m *manifest.Manifest) (map[string]string, error) {
	if m.Compose.Template != "with-postgres" && m.Compose.Template != "with-db" {
		return map[string]string{}, nil
	}
	spec, err := m.ResolveDatabase()
	if err != nil {
		return nil, err
	}
	return spec.Variables(), nil
}
