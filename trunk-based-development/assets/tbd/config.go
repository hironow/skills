package main

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/goccy/go-yaml"

	"github.com/hironow/skills/trunk-based-development/assets/tbd/core"
)

const configRelPath = ".tbd/config.yaml"

func parseConfigYAML(data []byte) (*core.Config, error) {
	var raw core.RawConfig
	if err := yaml.UnmarshalWithOptions(data, &raw, yaml.Strict()); err != nil {
		return nil, fmt.Errorf("parse %s: %w", configRelPath, err)
	}
	cfg, err := core.CompileConfig(raw)
	if err != nil {
		return nil, fmt.Errorf("validate %s: %w", configRelPath, err)
	}
	return cfg, nil
}

func loadConfig(repoRoot string) (*core.Config, error) {
	data, err := os.ReadFile(filepath.Join(repoRoot, filepath.FromSlash(configRelPath))) //nolint:gosec // G304: fixed repo-relative config path
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", configRelPath, err)
	}
	return parseConfigYAML(data)
}

func loadConfigAtRev(repoRoot, rev string) (cfg *core.Config, invalid bool) {
	data, exists, err := gitShowFile(repoRoot, rev, configRelPath)
	if err != nil {
		return nil, true
	}
	if !exists {
		return nil, false
	}
	cfg, err = parseConfigYAML(data)
	if err != nil {
		return nil, true
	}
	return cfg, false
}
