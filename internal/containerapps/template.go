package containerapps

import (
	"github.com/riyaz7us/deployberry/internal/containerapps/manifest"
	"github.com/riyaz7us/deployberry/internal/shared/repository"

	"go.yaml.in/yaml/v3"
)

// An app's template is stored with it at install and at every update, unsubstituted, so that its
// settings can be applied again later without fetching a newer template (see applySettings).

// templateYAML encodes a template for ContainerApp.Template.
func templateYAML(m *manifest.Manifest) string {
	data, err := yaml.Marshal(m)
	if err != nil {
		return ""
	}
	return string(data)
}

// storedTemplate returns the template stored with the app, or nil for apps installed before templates
// were stored, until their next update.
func storedTemplate(containerApp *repository.ContainerApp) *manifest.Manifest {
	if containerApp.Template == "" {
		return nil
	}
	m, err := manifest.Parse([]byte(containerApp.Template))
	if err != nil {
		return nil
	}
	return m
}
