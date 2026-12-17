package config

import (
	"bytes"
	_ "embed"
	"fmt"
	"strings"
	"text/template"

	"go.yaml.in/yaml/v3"

	"github.com/omagentic/gl-token-creator/internal/preset"
)

//go:embed template.yaml.tmpl
var templateText string

var tmpl = template.Must(template.New("config").Funcs(template.FuncMap{
	"yaml": yamlScalar,
}).Parse(templateText))

// TemplateOptions fills in a generated config.
type TemplateOptions struct {
	// File is the config's file name, shown in the usage hints.
	File        string
	Host        string
	Name        string
	Description string
	ExpiresIn   string
	// OmarigRigs is the path to an omarig rigs.yaml as it should appear in
	// the config (relative to the config file, with forward slashes). Empty
	// for a plain config with a placeholder project.
	OmarigRigs string
}

// Render returns a commented config file for opts. The result parses and
// passes Validate.
func Render(opts TemplateOptions) ([]byte, error) {
	if opts.File == "" {
		opts.File = DefaultFile
	}
	if opts.ExpiresIn == "" {
		opts.ExpiresIn = DefaultExpiresIn
	}
	if opts.Description == "" {
		opts.Description = "Created by gl-token-creator"
	}
	data := struct {
		TemplateOptions
		Resource, User, Excluded []preset.Permission
	}{opts, preset.Resource, preset.User, preset.Excluded}
	var buf bytes.Buffer
	if err := tmpl.Execute(&buf, data); err != nil {
		return nil, fmt.Errorf("render config template: %w", err)
	}
	return buf.Bytes(), nil
}

// yamlScalar renders s as a YAML scalar, quoted where YAML needs it.
func yamlScalar(s string) (string, error) {
	out, err := yaml.Marshal(s)
	if err != nil {
		return "", err
	}
	return strings.TrimSuffix(string(out), "\n"), nil
}
