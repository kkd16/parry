package setup

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

type InstallStatus int

const (
	NotInstalled InstallStatus = iota
	AlreadyInstalled
	Installed
	Updated
)

type HookConfigurer struct {
	Name          string
	Path          func() (string, error)
	EventKey      string
	Entry         map[string]any
	MatchHandler  func(entry map[string]any) map[string]any
	Defaults      map[string]any
	FindAlternate func(path string) (string, error)
	UpdateHandler func(handler map[string]any) bool
}

func HomePath(path string) (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("finding home directory: %w", err)
	}
	return filepath.Join(home, path), nil
}

func (h *HookConfigurer) Installed() (bool, error) {
	_, status, err := h.configure(false)
	return status == AlreadyInstalled, err
}

func (h *HookConfigurer) Install() (string, InstallStatus, error) {
	return h.configure(true)
}

func (h *HookConfigurer) configure(install bool) (string, InstallStatus, error) {
	path, err := h.Path()
	if err != nil {
		return "", NotInstalled, err
	}
	target, err := openConfig(path)
	if err != nil {
		return path, NotInstalled, err
	}
	data := target.data
	hooks, ok := data["hooks"].(map[string]any)
	if data["hooks"] != nil && !ok {
		return path, NotInstalled, fmt.Errorf("parsing %s: hooks must be a JSON object", path)
	}
	entries, ok := hooks[h.EventKey].([]any)
	if hooks[h.EventKey] != nil && !ok {
		return path, NotInstalled, fmt.Errorf("parsing %s: hooks.%s must be a JSON array", path, h.EventKey)
	}
	for _, existing := range entries {
		entry, _ := existing.(map[string]any)
		if handler := h.MatchHandler(entry); handler != nil {
			if install && h.UpdateHandler != nil && h.UpdateHandler(handler) {
				return path, Updated, target.write()
			}
			return path, AlreadyInstalled, nil
		}
	}
	if h.FindAlternate != nil {
		alternate, err := h.FindAlternate(path)
		switch {
		case err != nil:
			return path, NotInstalled, err
		case alternate != "":
			return alternate, AlreadyInstalled, nil
		}
	}
	if !install {
		return path, NotInstalled, nil
	}
	for key, value := range h.Defaults {
		if _, exists := data[key]; !exists {
			data[key] = value
		}
	}
	if hooks == nil {
		hooks = make(map[string]any)
	}
	hooks[h.EventKey] = append(entries, h.Entry)
	data["hooks"] = hooks
	return path, Installed, target.write()
}

type jsonConfig struct {
	path string
	perm os.FileMode
	data map[string]any
}

func openConfig(path string) (*jsonConfig, error) {
	target := &jsonConfig{path: path, perm: 0o600, data: make(map[string]any)}
	info, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return target, nil
	}
	if err != nil {
		return nil, fmt.Errorf("checking %s: %w", path, err)
	}
	if info.Mode()&os.ModeSymlink != 0 {
		target.path, err = filepath.EvalSymlinks(path)
		if err != nil {
			return nil, fmt.Errorf("resolving %s: %w", path, err)
		}
		info, err = os.Stat(target.path)
		if err != nil {
			return nil, fmt.Errorf("checking %s: %w", path, err)
		}
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("reading %s: expected a regular file", path)
	}
	file, err := os.Open(target.path)
	if err != nil {
		return nil, fmt.Errorf("reading %s: %w", path, err)
	}
	defer func() { _ = file.Close() }()
	decoder := json.NewDecoder(file)
	decoder.UseNumber()
	if err := decoder.Decode(&target.data); err != nil {
		return nil, fmt.Errorf("parsing %s: %w", path, err)
	}
	if target.data == nil || decoder.Decode(new(json.RawMessage)) != io.EOF {
		return nil, fmt.Errorf("parsing %s: expected a single JSON object", path)
	}
	target.perm = info.Mode().Perm()
	return target, nil
}

func (c *jsonConfig) write() error {
	dir := filepath.Dir(c.path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("creating directory for %s: %w", c.path, err)
	}
	tmp, err := os.CreateTemp(dir, ".parry-hook-*")
	if err != nil {
		return fmt.Errorf("creating temporary config for %s: %w", c.path, err)
	}
	defer func() {
		_ = tmp.Close()
		_ = os.Remove(tmp.Name())
	}()
	encoder := json.NewEncoder(tmp)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(c.data); err != nil {
		return fmt.Errorf("writing %s: %w", c.path, err)
	}
	if err := tmp.Chmod(c.perm); err != nil {
		return fmt.Errorf("setting permissions on %s: %w", c.path, err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("closing temporary config for %s: %w", c.path, err)
	}
	if err := os.Rename(tmp.Name(), c.path); err != nil {
		return fmt.Errorf("replacing %s: %w", c.path, err)
	}
	return nil
}
