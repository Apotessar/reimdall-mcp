// Package config reads config.json, which lives next to the binary (as with REI3).
// REImdall never writes this file.
package config

import (
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strings"
)

type Config struct {
	Web struct {
		Listen string `json:"listen"`
		Port   int    `json:"port"`
		Cert   string `json:"cert"`
		Key    string `json:"key"`
	} `json:"web"`
	Auth struct {
		Tokens []Token `json:"tokens"` // named bearer tokens (U18); OAuth is a later add-on
	} `json:"auth"`
	Paths struct {
		Packages string `json:"packages"`
		Data     string `json:"data"`
		Log      string `json:"log"`
	} `json:"paths"`
	Instances []Instance `json:"instances"`
	// PrivateMode (V16, U25): true (default) hides request payloads in log messages and shortens IP addresses.
	// false is meant for a fully local model, whose users are admins with data access anyway.
	// Passwords in log messages are masked in both modes. Instances may override it.
	PrivateMode *bool `json:"private_mode,omitempty"`
}

// InternalProfile reads instance.config; only einstellungen_zeigen uses it, with the fixed key list
// from the version package (U28). Tokens never get it.
const InternalProfile = "konfig"

// Token grants one person or client access to the listed profiles (e.g. betrieb, review).
type Token struct {
	Name     string   `json:"name"`
	Token    string   `json:"token"`
	Profiles []string `json:"profiles"`
}

// CheckTokens rejects short, duplicate or profile-less tokens.
func (c *Config) CheckTokens() error {
	if len(c.Auth.Tokens) == 0 {
		return fmt.Errorf("config.json: auth.tokens is empty")
	}
	seen := map[string]bool{}
	for _, t := range c.Auth.Tokens {
		switch {
		case t.Name == "" || seen["n:"+t.Name]:
			return fmt.Errorf("config.json: token name %q missing or not unique", t.Name)
		case len(t.Token) < 32 || seen["t:"+t.Token]:
			return fmt.Errorf("config.json: token of %q must have at least 32 characters and be unique", t.Name)
		case len(t.Profiles) == 0:
			return fmt.Errorf("config.json: token of %q has no profiles", t.Name)
		case slices.Contains(t.Profiles, InternalProfile):
			return fmt.Errorf("config.json: token of %q: profile %s is internal (einstellungen_zeigen uses it), not for tokens", t.Name, InternalProfile)
		}
		seen["n:"+t.Name], seen["t:"+t.Token] = true, true
	}
	return nil
}

// CheckInstances requires exactly one instance: REImdall runs next to one REI3 server
// (README restriction, decision U29), so tools take no instance parameter.
func (c *Config) CheckInstances() error {
	if len(c.Instances) != 1 || c.Instances[0].Name == "" {
		return fmt.Errorf("config.json: exactly one named instance required (REImdall runs next to one REI3 server), found %d", len(c.Instances))
	}
	return nil
}

type Instance struct {
	Name             string `json:"name"`
	StatusURL        string `json:"statusUrl"`
	StatusSkipVerify bool   `json:"statusSkipVerify"`
	DB               struct {
		Host    string `json:"host"`
		Port    int    `json:"port"`
		Name    string `json:"name"`
		SSLMode string `json:"sslMode"`
	} `json:"db"`
	Profiles map[string]Profile `json:"profiles"`
	// Dirs are the REI3 directories (REI3 config.json "paths", absolute): transfer, export, import, files.
	// Empty = not configured. certificates and temp are never read.
	Dirs map[string]string `json:"dirs"`
	// PrivateMode overrides the global private_mode for this instance.
	PrivateMode *bool `json:"private_mode,omitempty"`
}

// Profile holds the blue/green login roles of one profile; Active is 1 or 2.
type Profile struct {
	Roles  []string `json:"roles"`
	Active int      `json:"active"`
	Pass   string   `json:"pass"`
}

func Load(path string) (*Config, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var c Config
	if err := json.Unmarshal(b, &c); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if c.Paths.Packages == "" {
		c.Paths.Packages = "packages/"
	}
	return &c, nil
}

func (c *Config) Instance(name string) (*Instance, error) {
	for i := range c.Instances {
		if c.Instances[i].Name == name {
			return &c.Instances[i], nil
		}
	}
	return nil, fmt.Errorf("unknown instance %q", name)
}

// ConnString builds a libpq-style connection string for one profile.
func (in *Instance) ConnString(profile string) (string, error) {
	p, ok := in.Profiles[profile]
	if !ok || p.Active < 1 || p.Active > len(p.Roles) {
		return "", fmt.Errorf("instance %s: profile %q not configured", in.Name, profile)
	}
	ssl := in.DB.SSLMode
	if ssl == "" {
		ssl = "require"
	}
	pass := strings.NewReplacer(`\`, `\\`, `'`, `\'`).Replace(p.Pass)
	return fmt.Sprintf("host=%s port=%d dbname=%s user=%s password='%s' sslmode=%s application_name=reimdall",
		in.DB.Host, in.DB.Port, in.DB.Name, p.Roles[p.Active-1], pass, ssl), nil
}

// Private reports whether private mode applies to an instance: instance setting, else global, else true.
func (c *Config) Private(instance string) bool {
	if in, err := c.Instance(instance); err == nil && in.PrivateMode != nil {
		return *in.PrivateMode
	}
	if c.PrivateMode != nil {
		return *c.PrivateMode
	}
	return true
}
