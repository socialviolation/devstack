package agentclient

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const (
	// ClaudeSettingsRel is the project-relative path Claude Code reads for hooks.
	ClaudeSettingsRel = ".claude/settings.json"
	// ClaudePrimeCommand is the SessionStart hook command for Claude Code.
	ClaudePrimeCommand = "devstack prime --json"

	cursorHooksRel      = ".cursor/hooks.json"
	cursorPrimeCommand  = "devstack prime --format=cursor"
	geminiSettingsRel   = ".gemini/settings.json"
	geminiPrimeCommand  = "devstack prime --format=gemini"
	codexHooksRel       = ".codex/hooks.json"
	codexPrimeCommand   = "devstack prime"
	agyHooksRel         = ".agents/hooks.json"
	agyPrimeCommand     = "devstack prime --format=antigravity"
	opencodePluginRel   = ".opencode/plugins/devstack-prime.ts"
)

// ClaudePrimeMatchers are every SessionStart matcher Claude Code defines.
var ClaudePrimeMatchers = []string{"startup", "resume", "clear", "compact", "fork"}

var (
	geminiPrimeMatchers = []string{"startup", "resume", "clear"}
	codexPrimeMatchers  = []string{"startup", "resume", "compact"}
)

// IsPrimeCommand reports whether cmd already invokes `devstack prime`, whatever
// flags the user added, so devstack never appends a near-duplicate.
func IsPrimeCommand(cmd string) bool {
	return strings.Contains(cmd, "devstack prime")
}

// --- Claude Code (.claude/settings.json) ---

type claudeClient struct{}

func (claudeClient) ID() string        { return "claude" }
func (claudeClient) Name() string      { return "Claude Code" }
func (claudeClient) ConfigRel() string { return ClaudeSettingsRel }

func (claudeClient) EnsureHook(dir string) (bool, error) {
	return ensureMatchedSessionStartHook(dir, ClaudeSettingsRel, ClaudePrimeMatchers, func() map[string]any {
		return map[string]any{"type": "command", "command": ClaudePrimeCommand}
	})
}

func (claudeClient) HookPending(dir string) bool {
	return matchedSessionStartPending(dir, ClaudeSettingsRel, ClaudePrimeMatchers, func() map[string]any {
		return map[string]any{"type": "command", "command": ClaudePrimeCommand}
	})
}

// MergeClaudePrimeHook adds the prime hook to each Claude Code matcher that
// does not run it yet, and reports whether anything changed.
func MergeClaudePrimeHook(sessionStart []any) ([]any, bool) {
	return mergeMatchedSessionStart(sessionStart, ClaudePrimeMatchers, func() map[string]any {
		return map[string]any{"type": "command", "command": ClaudePrimeCommand}
	})
}

// --- Gemini CLI (.gemini/settings.json) ---

type geminiClient struct{}

func (geminiClient) ID() string        { return "gemini" }
func (geminiClient) Name() string      { return "Gemini CLI" }
func (geminiClient) ConfigRel() string { return geminiSettingsRel }

func (geminiClient) EnsureHook(dir string) (bool, error) {
	return ensureMatchedSessionStartHook(dir, geminiSettingsRel, geminiPrimeMatchers, func() map[string]any {
		return map[string]any{"name": "devstack-prime", "type": "command", "command": geminiPrimeCommand}
	})
}

func (geminiClient) HookPending(dir string) bool {
	return matchedSessionStartPending(dir, geminiSettingsRel, geminiPrimeMatchers, func() map[string]any {
		return map[string]any{"name": "devstack-prime", "type": "command", "command": geminiPrimeCommand}
	})
}

// --- OpenAI Codex CLI (.codex/hooks.json) ---

type codexClient struct{}

func (codexClient) ID() string        { return "codex" }
func (codexClient) Name() string      { return "Codex" }
func (codexClient) ConfigRel() string { return codexHooksRel }

func (codexClient) EnsureHook(dir string) (bool, error) {
	return ensureMatchedSessionStartHook(dir, codexHooksRel, codexPrimeMatchers, func() map[string]any {
		return map[string]any{"type": "command", "command": codexPrimeCommand}
	})
}

func (codexClient) HookPending(dir string) bool {
	return matchedSessionStartPending(dir, codexHooksRel, codexPrimeMatchers, func() map[string]any {
		return map[string]any{"type": "command", "command": codexPrimeCommand}
	})
}

// --- Cursor (.cursor/hooks.json) ---

type cursorClient struct{}

func (cursorClient) ID() string        { return "cursor" }
func (cursorClient) Name() string      { return "Cursor" }
func (cursorClient) ConfigRel() string { return cursorHooksRel }

func (cursorClient) EnsureHook(dir string) (bool, error) {
	path := filepath.Join(dir, cursorHooksRel)
	cfg, err := readJSONObject(path)
	if err != nil {
		return false, err
	}
	if _, ok := cfg["version"]; !ok {
		cfg["version"] = 1
	}
	hooks, _ := cfg["hooks"].(map[string]any)
	if hooks == nil {
		hooks = map[string]any{}
	}
	sessionStart, _ := hooks["sessionStart"].([]any)
	if hasPrimeHook(sessionStart) {
		return false, nil
	}
	hooks["sessionStart"] = append(sessionStart, map[string]any{"command": cursorPrimeCommand})
	cfg["hooks"] = hooks
	return true, writeJSONObject(path, cfg)
}

func (cursorClient) HookPending(dir string) bool {
	cfg, err := readExistingJSONObject(filepath.Join(dir, cursorHooksRel))
	if err != nil {
		return true
	}
	hooks, _ := cfg["hooks"].(map[string]any)
	sessionStart, _ := hooks["sessionStart"].([]any)
	return !hasPrimeHook(sessionStart)
}

// --- Antigravity (.agents/hooks.json) ---

type antigravityClient struct{}

func (antigravityClient) ID() string        { return "antigravity" }
func (antigravityClient) Name() string      { return "Antigravity" }
func (antigravityClient) ConfigRel() string { return agyHooksRel }

func (antigravityClient) EnsureHook(dir string) (bool, error) {
	path := filepath.Join(dir, agyHooksRel)
	cfg, err := readJSONObject(path)
	if err != nil {
		return false, err
	}
	if antigravityHasPrimeHook(cfg) {
		return false, nil
	}
	cfg["devstack-prime"] = map[string]any{
		"SessionStart": []any{
			map[string]any{
				"type":    "command",
				"command": agyPrimeCommand,
			},
		},
	}
	return true, writeJSONObject(path, cfg)
}

func (antigravityClient) HookPending(dir string) bool {
	cfg, err := readExistingJSONObject(filepath.Join(dir, agyHooksRel))
	if err != nil {
		return true
	}
	return !antigravityHasPrimeHook(cfg)
}

func antigravityHasPrimeHook(cfg map[string]any) bool {
	for _, raw := range cfg {
		entry, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		if enabled, ok := entry["enabled"].(bool); ok && !enabled {
			continue
		}
		sessionStart, _ := entry["SessionStart"].([]any)
		if hasPrimeHook(sessionStart) {
			return true
		}
	}
	return false
}

// --- OpenCode (.opencode/plugins/devstack-prime.ts) ---

const opencodePluginSource = `// Generated by devstack init. Runs 'devstack prime' once per session.
const primed = new Map<string, string>();

export const DevstackPrimePlugin = async () => {
  return {
    "experimental.chat.system.transform": async (
      input: { sessionID?: string },
      output: { system: string[] }
    ) => {
      const key = input?.sessionID ?? "default";
      let briefing = primed.get(key);
      if (briefing === undefined) {
        const proc = Bun.spawnSync(["devstack", "prime"], {
          stdout: "pipe",
          stderr: "ignore",
        });
        briefing = proc.exitCode === 0 ? proc.stdout.toString().trim() : "";
        primed.set(key, briefing);
      }
      if (briefing) {
        output.system.push(briefing);
      }
    },
  };
};

export default DevstackPrimePlugin;
`

type opencodeClient struct{}

func (opencodeClient) ID() string        { return "opencode" }
func (opencodeClient) Name() string      { return "OpenCode" }
func (opencodeClient) ConfigRel() string { return opencodePluginRel }

func opencodeHasPrime(s string) bool {
	return IsPrimeCommand(s) || (strings.Contains(s, `"devstack"`) && strings.Contains(s, `"prime"`))
}

func (opencodeClient) EnsureHook(dir string) (bool, error) {
	path := filepath.Join(dir, opencodePluginRel)
	want := []byte(opencodePluginSource)
	if existing, err := os.ReadFile(path); err == nil {
		if bytes.Equal(existing, want) || opencodeHasPrime(string(existing)) {
			return false, nil
		}
	} else if !os.IsNotExist(err) {
		return false, fmt.Errorf("devstack can not read %s: %w", path, err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return false, fmt.Errorf("devstack can not create %s: %w", filepath.Dir(path), err)
	}
	if err := os.WriteFile(path, want, 0644); err != nil {
		return false, fmt.Errorf("devstack can not write %s: %w", path, err)
	}
	return true, nil
}

func (opencodeClient) HookPending(dir string) bool {
	data, err := os.ReadFile(filepath.Join(dir, opencodePluginRel))
	if err != nil {
		return true
	}
	return !opencodeHasPrime(string(data))
}

// --- Shared JSON helpers for matcher-based SessionStart hooks ---

func ensureMatchedSessionStartHook(dir, rel string, matchers []string, entryFn func() map[string]any) (bool, error) {
	path := filepath.Join(dir, rel)
	settings, err := readJSONObject(path)
	if err != nil {
		return false, err
	}

	hooks, _ := settings["hooks"].(map[string]any)
	if hooks == nil {
		hooks = map[string]any{}
	}
	sessionStart, _ := hooks["SessionStart"].([]any)

	updated, changed := mergeMatchedSessionStart(sessionStart, matchers, entryFn)
	if !changed {
		return false, nil
	}

	hooks["SessionStart"] = updated
	settings["hooks"] = hooks
	return true, writeJSONObject(path, settings)
}

func matchedSessionStartPending(dir, rel string, matchers []string, entryFn func() map[string]any) bool {
	settings, err := readExistingJSONObject(filepath.Join(dir, rel))
	if err != nil {
		return true
	}
	hooks, _ := settings["hooks"].(map[string]any)
	sessionStart, _ := hooks["SessionStart"].([]any)
	_, changed := mergeMatchedSessionStart(sessionStart, matchers, entryFn)
	return changed
}

func mergeMatchedSessionStart(sessionStart []any, matchers []string, entryFn func() map[string]any) ([]any, bool) {
	changed := false
	for _, matcher := range matchers {
		entry := findMatcherEntry(sessionStart, matcher)
		if entry == nil {
			sessionStart = append(sessionStart, map[string]any{
				"matcher": matcher,
				"hooks":   []any{entryFn()},
			})
			changed = true
			continue
		}
		inner, _ := entry["hooks"].([]any)
		if hasPrimeHook(inner) {
			continue
		}
		entry["hooks"] = append(inner, entryFn())
		changed = true
	}
	return sessionStart, changed
}

func findMatcherEntry(sessionStart []any, matcher string) map[string]any {
	for _, raw := range sessionStart {
		entry, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		if s, _ := entry["matcher"].(string); s == matcher {
			return entry
		}
	}
	return nil
}

func hasPrimeHook(inner []any) bool {
	for _, raw := range inner {
		h, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		if cmd, _ := h["command"].(string); IsPrimeCommand(cmd) {
			return true
		}
	}
	return false
}

func readJSONObject(path string) (map[string]any, error) {
	obj := map[string]any{}
	existing, err := os.ReadFile(path)
	switch {
	case err == nil:
		if uerr := json.Unmarshal(existing, &obj); uerr != nil {
			return nil, fmt.Errorf("%s is not valid JSON, so devstack did not touch it: %w", path, uerr)
		}
	case !os.IsNotExist(err):
		return nil, fmt.Errorf("devstack can not read %s: %w", path, err)
	}
	return obj, nil
}

func readExistingJSONObject(path string) (map[string]any, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	obj := map[string]any{}
	if err := json.Unmarshal(data, &obj); err != nil {
		return nil, err
	}
	return obj, nil
}

func writeJSONObject(path string, obj map[string]any) error {
	data, err := json.MarshalIndent(obj, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return fmt.Errorf("devstack can not create %s: %w", filepath.Dir(path), err)
	}
	if err := os.WriteFile(path, append(data, '\n'), 0644); err != nil {
		return fmt.Errorf("devstack can not write %s: %w", path, err)
	}
	return nil
}
