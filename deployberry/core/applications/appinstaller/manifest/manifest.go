package manifest

import (
	"fmt"

	"go.yaml.in/yaml/v3"
)

// Manifest represents the root of a .manifest.yaml file
type Manifest struct {
	Name           string          `yaml:"name"`
	DisplayName    string          `yaml:"display_name"`
	Description    string          `yaml:"description"`
	Version        string          `yaml:"version"`
	Icon           string          `yaml:"icon"`
	Tags           []string        `yaml:"tags"`
	Runtime        []Runtime       `yaml:"runtime"`
	SystemPackages []SystemPackage `yaml:"system_packages"`
	Tools          []Tool          `yaml:"tools"`
	Deploy         Deploy          `yaml:"deploy"`
	Database       Database        `yaml:"database"`
	InMemory       []InMemoryDB    `yaml:"in_memory,omitempty"`
	Webserver      Webserver       `yaml:"webserver"`
	Process        Process         `yaml:"process"`
	Variables      []Variable      `yaml:"variables"`
	Hooks          Hooks           `yaml:"hooks"`
	Install        []Step          `yaml:"install"`
	Commands       map[string]Cmd  `yaml:"commands"`
	Update         []Step          `yaml:"update"`
	Delete         DeleteConfig    `yaml:"delete"`
	EditableFiles  []string        `yaml:"editable_files"`
}

type Runtime struct {
	Language string `yaml:"language"`
	Version  string `yaml:"version"`
}

type SystemPackage struct {
	Name string `yaml:"name"`
	Apt  string `yaml:"apt"`
	Dnf  string `yaml:"dnf"`
}

type Tool struct {
	Name     string `yaml:"name"`
	Url      string `yaml:"url"`
	Run      string `yaml:"run"`
	Dest     string `yaml:"dest"`
	Verify   string `yaml:"verify"`
	Npm      string `yaml:"npm"`
	Pip      string `yaml:"pip"`
	Composer string `yaml:"composer"`
}

type Deploy struct {
	Required    *bool      `yaml:"required,omitempty"`    // whether deployment is mandatory
	Default     string     `yaml:"default"`               // git|upload|manual - default method
	Git         *GitDeploy `yaml:"git,omitempty"`         // git deployment config
	Upload      bool       `yaml:"upload,omitempty"`      // enable upload method
	Manual      bool       `yaml:"manual,omitempty"`      // enable manual path method
	Destination string     `yaml:"destination,omitempty"` // optional subdirectory
}

type GitDeploy struct {
	Source   string `yaml:"source"`             // git URL
	Branch   string `yaml:"branch"`             // optional branch
	Blobless bool   `yaml:"blobless,omitempty"` // optional — whether to use a blobless clone
}

type Database struct {
	Required bool             `yaml:"required"`
	Engines  []DatabaseEngine `yaml:"engines"`
}

type DatabaseEngine struct {
	Name    string `yaml:"name"`
	Version string `yaml:"version"`
}

type InMemoryDB struct {
	Name    string `yaml:"name"`
	Version string `yaml:"version"`
}

type Webserver struct {
	Mode string `yaml:"mode"` // php-fpm, proxy, static
	Root string `yaml:"root"`
	Port int    `yaml:"port"`
}

type Process struct {
	Manager string `yaml:"manager"` // oxmgr, systemd, none (pmc and pm2 are treated as oxmgr)
	Start   string `yaml:"start"`
	Bash    string `yaml:"bash,omitempty"`
	Name    string `yaml:"name"`
}

// GetStartCommand returns the shell command that starts the app. `bash` wins over `start`;
// both run through bash, so `start` is enough for most manifests.
func (p Process) GetStartCommand() string {
	if p.Bash != "" {
		return p.Bash
	}
	return p.Start
}

// IsManaged reports whether DeployBerry supervises the process itself.
func (p Process) IsManaged() bool {
	return p.Manager != "none" && p.Manager != "systemd"
}

type Variable struct {
	Key      string   `yaml:"key" json:"key"`
	Prompt   string   `yaml:"prompt" json:"prompt"`
	Default  string   `yaml:"default" json:"default"`
	Required bool     `yaml:"required" json:"required"`
	Secret   bool     `yaml:"secret" json:"secret"`
	Options  []string `yaml:"options,omitempty" json:"options,omitempty"`
	Type     string   `yaml:"type,omitempty" json:"type,omitempty"`     // text, number, select
	Helper   string   `yaml:"helper,omitempty" json:"helper,omitempty"` // Help text for UI
}

type Hooks struct {
	PreInstall  string `yaml:"pre_install"`
	PostInstall string `yaml:"post_install"`
	PreUpdate   string `yaml:"pre_update"`
	PostUpdate  string `yaml:"post_update"`
	PreDelete   string `yaml:"pre_delete"`
	PostDelete  string `yaml:"post_delete"`
}

type WebProxyConfig struct {
	Domain      string `yaml:"domain,omitempty" json:"domain,omitempty"`
	ProxyTo     string `yaml:"proxy_to,omitempty" json:"proxy_to,omitempty"`
	RootPath    string `yaml:"root_path,omitempty" json:"root_path,omitempty"`
	PHPVersion  string `yaml:"php_version,omitempty" json:"php_version,omitempty"`
	EnableGzip  bool   `yaml:"enable_gzip,omitempty" json:"enable_gzip,omitempty"`
	EnableCache bool   `yaml:"enable_cache,omitempty" json:"enable_cache,omitempty"`
}

func (w *WebProxyConfig) UnmarshalYAML(unmarshal func(interface{}) error) error {
	var strVal string
	if err := unmarshal(&strVal); err == nil {
		w.Domain = strVal
		return nil
	}

	type rawWebProxy WebProxyConfig
	var raw rawWebProxy
	if err := unmarshal(&raw); err != nil {
		return err
	}
	*w = WebProxyConfig(raw)
	return nil
}

type Step struct {
	Name           string          `yaml:"name"`
	Run            string          `yaml:"run,omitempty"`
	Oxmgr          string          `yaml:"oxmgr,omitempty"` // e.g. "restart {APP_NAME}"
	Pmc            string          `yaml:"pmc,omitempty"`   // older spelling of oxmgr
	RestartProcess bool            `yaml:"restart_process,omitempty"`
	CreateWebProxy *WebProxyConfig `yaml:"create_webproxy,omitempty"`
	DeleteWebProxy string          `yaml:"delete_webproxy,omitempty"`
}

type Cmd struct {
	Label          string          `yaml:"label"`
	Run            string          `yaml:"run,omitempty"`
	Oxmgr          string          `yaml:"oxmgr,omitempty"` // e.g. "restart {APP_NAME}"
	Pmc            string          `yaml:"pmc,omitempty"`   // older spelling of oxmgr
	RestartProcess bool            `yaml:"restart_process,omitempty"`
	CreateWebProxy *WebProxyConfig `yaml:"create_webproxy,omitempty"`
	DeleteWebProxy string          `yaml:"delete_webproxy,omitempty"`
	Args           []string        `yaml:"args,omitempty"`
}

// ProcessAction returns the process manager action of the step, if any.
func (s Step) ProcessAction() string {
	if s.Oxmgr != "" {
		return s.Oxmgr
	}
	return s.Pmc
}

// IsEmpty reports whether the step does nothing, for example because its action is misspelled.
func (s Step) IsEmpty() bool {
	return s.Run == "" && s.ProcessAction() == "" && !s.RestartProcess && s.CreateWebProxy == nil && s.DeleteWebProxy == ""
}

// AsStep returns the parts of a command that it shares with install and update steps.
func (c Cmd) AsStep() Step {
	return Step{
		Name:           c.Label,
		Run:            c.Run,
		Oxmgr:          c.Oxmgr,
		Pmc:            c.Pmc,
		RestartProcess: c.RestartProcess,
		CreateWebProxy: c.CreateWebProxy,
		DeleteWebProxy: c.DeleteWebProxy,
	}
}

type DeleteConfig struct {
	DropDatabase          bool   `yaml:"drop_database"`
	RemoveWebserverConfig bool   `yaml:"remove_webserver_config"`
	RemoveFiles           bool   `yaml:"remove_files"`
	PreDelete             string `yaml:"pre_delete"`
}

func (s *SystemPackage) ResolveForOS(os string) string {
	switch os {
	case "apt":
		if s.Apt != "" {
			return s.Apt
		}
	case "dnf":
		if s.Dnf != "" {
			return s.Dnf
		}
	}
	return s.Name // Fallback to the simple name if OS-specific isn't defined
}

// Parse takes raw YAML bytes and returns a typed Manifest struct
func Parse(data []byte) (*Manifest, error) {
	var m Manifest
	if err := yaml.Unmarshal(data, &m); err != nil {
		return nil, fmt.Errorf("failed to parse manifest YAML: %w", err)
	}
	return &m, nil
}
