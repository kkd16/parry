package agents

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/BurntSushi/toml"
	"github.com/kkd16/parry/internal/setup"
)

const codexHookCommand = hookCommand + " --agent codex"

var codexConfigurer = &setup.HookConfigurer{
	Name:          "codex",
	Path:          codexConfigPath,
	EventKey:      preToolUseEvent,
	FindAlternate: findInlineCodexHook,
	MatchHandler: func(entry map[string]any) map[string]any {
		return findCommandHandler(entry, isCodexHook)
	},
	UpdateHandler: func(handler map[string]any) bool {
		_, configured := handler["onFailure"]
		return !configured && handler["command"] == codexHookCommand && addHookDefaults(handler, blockingCommandOptions)
	},
	Entry: map[string]any{
		"hooks": []any{commandHook(codexHookCommand, blockingCommandOptions)},
	},
}

func isCodexHook(handler map[string]any) bool {
	command, _ := handler["command"].(string)
	command = strings.TrimSpace(command)
	return handler["type"] == "command" && (command == codexHookCommand || command == hookCommand)
}

func findInlineCodexHook(jsonPath string) (string, error) {
	path := filepath.Join(filepath.Dir(jsonPath), "config.toml")
	var config map[string]toml.Primitive
	meta, err := toml.DecodeFile(path, &config)
	if os.IsNotExist(err) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("reading Codex hooks from %s: %w", path, err)
	}
	rawHooks, ok := config["hooks"]
	if !ok {
		return "", nil
	}
	var hooks map[string]toml.Primitive
	if err := meta.PrimitiveDecode(rawHooks, &hooks); err != nil {
		return "", fmt.Errorf("reading Codex hooks from %s: %w", path, err)
	}
	rawGroups, ok := hooks[preToolUseEvent]
	if !ok {
		return "", nil
	}
	var groups []map[string]toml.Primitive
	if err := meta.PrimitiveDecode(rawGroups, &groups); err != nil {
		return "", fmt.Errorf("reading Codex hooks from %s: %w", path, err)
	}
	for _, group := range groups {
		raw, ok := group["hooks"]
		if !ok {
			continue
		}
		var handlers []map[string]any
		if err := meta.PrimitiveDecode(raw, &handlers); err != nil {
			return "", fmt.Errorf("reading Codex hooks from %s: %w", path, err)
		}
		for _, handler := range handlers {
			if isCodexHook(handler) {
				return path, nil
			}
			if _, ok := handler["command"].(string); handler["type"] == "command" && !ok {
				return "", fmt.Errorf("reading Codex hooks from %s: command hook requires a string command", path)
			}
		}
	}
	return "", nil
}

func codexConfigPath() (string, error) {
	home := os.Getenv("CODEX_HOME")
	if home == "" || !utf8.ValidString(home) {
		return setup.HomePath(".codex/hooks.json")
	}
	resolved, err := filepath.EvalSymlinks(home)
	if err != nil {
		return "", fmt.Errorf("resolving CODEX_HOME %q: %w", home, err)
	}
	info, err := os.Stat(resolved)
	if err != nil {
		return "", fmt.Errorf("reading CODEX_HOME %q: %w", home, err)
	}
	if !info.IsDir() {
		return "", fmt.Errorf("CODEX_HOME %q is not a directory", home)
	}
	absolute, err := filepath.Abs(resolved)
	if err != nil {
		return "", fmt.Errorf("resolving CODEX_HOME %q: %w", home, err)
	}
	return filepath.Join(absolute, "hooks.json"), nil
}
