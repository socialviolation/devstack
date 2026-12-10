package agentclient

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// Client describes a coding agent client that devstack can detect and wire a
// session-start priming hook into.
type Client interface {
	// ID is the canonical CLI identifier (for example "claude" or "cursor").
	ID() string
	// Name is the human-readable display name.
	Name() string
	// ConfigRel is the project-relative path of the hook file devstack manages.
	ConfigRel() string
	// EnsureHook merges devstack's session-start prime hook into dir's project
	// config and reports whether it changed the file on disk.
	EnsureHook(dir string) (bool, error)
	// HookPending reports whether dir's project config is missing or lacks
	// devstack's prime hook. It reads only and changes nothing.
	HookPending(dir string) bool
}

// Detection records a client found on this machine or in a workspace, together
// with the signals that matched it.
type Detection struct {
	Client  Client
	Reasons []string
}

// Detector probes the environment, project directories and user installation to
// find which agent clients are present.
type Detector struct {
	Getenv   func(string) string
	LookPath func(string) (string, error)
	HomeDir  func() (string, error)
}

// DefaultDetector uses the live process environment, PATH and user home.
func DefaultDetector() Detector {
	return Detector{
		Getenv:   os.Getenv,
		LookPath: exec.LookPath,
		HomeDir:  os.UserHomeDir,
	}
}

type clientSpec struct {
	client     Client
	aliases    []string
	envVars    []string
	projectRel []string
	binaries   []string
	homeRel    []string
}

var registry = []clientSpec{
	{
		client:     claudeClient{},
		aliases:    []string{"claude-code"},
		envVars:    []string{"CLAUDECODE", "CLAUDE_CODE_ENTRYPOINT"},
		projectRel: []string{".claude", "CLAUDE.md"},
		binaries:   []string{"claude"},
		homeRel:    []string{".claude"},
	},
	{
		client:     cursorClient{},
		envVars:    []string{"CURSOR_AGENT", "CURSOR_CLI", "CURSOR_TRACE_ID"},
		projectRel: []string{".cursor", ".cursorrules"},
		binaries:   []string{"cursor", "cursor-agent"},
		homeRel:    []string{".cursor"},
	},
	{
		client:     geminiClient{},
		aliases:    []string{"gemini-cli"},
		envVars:    []string{"GEMINI_CLI"},
		projectRel: []string{".gemini", "GEMINI.md"},
		binaries:   []string{"gemini"},
		// Check settings.json rather than ~/.gemini alone because Antigravity
		// also stores data under ~/.gemini/.
		homeRel: []string{filepath.Join(".gemini", "settings.json")},
	},
	{
		client:     codexClient{},
		envVars:    []string{"CODEX_CI", "CODEX_SANDBOX", "CODEX_THREAD_ID"},
		projectRel: []string{".codex"},
		binaries:   []string{"codex"},
		homeRel:    []string{".codex"},
	},
	{
		client:     antigravityClient{},
		aliases:    []string{"agy"},
		envVars:    []string{"ANTIGRAVITY_CLI", "ANTIGRAVITY_AGENT"},
		projectRel: []string{".agents", ".agent"},
		binaries:   []string{"agy"},
		homeRel:    []string{filepath.Join(".gemini", "antigravity-cli"), filepath.Join(".gemini", "antigravity")},
	},
	{
		client:     opencodeClient{},
		envVars:    []string{"OPENCODE"},
		projectRel: []string{".opencode", "opencode.json"},
		binaries:   []string{"opencode"},
		homeRel:    []string{filepath.Join(".config", "opencode")},
	},
}

// All returns every supported agent client in registry order.
func All() []Client {
	out := make([]Client, len(registry))
	for i, s := range registry {
		out[i] = s.client
	}
	return out
}

// AllIDs returns the canonical ID of every supported client.
func AllIDs() []string {
	out := make([]string, len(registry))
	for i, s := range registry {
		out[i] = s.client.ID()
	}
	return out
}

// ConfigPaths returns the project-relative hook config path of every supported
// client.
func ConfigPaths() []string {
	out := make([]string, len(registry))
	for i, s := range registry {
		out[i] = s.client.ConfigRel()
	}
	return out
}

// ByID looks up a client by canonical ID or alias (case-insensitive).
func ByID(id string) (Client, bool) {
	want := strings.ToLower(strings.TrimSpace(id))
	for _, s := range registry {
		if s.client.ID() == want {
			return s.client, true
		}
		for _, a := range s.aliases {
			if a == want {
				return s.client, true
			}
		}
	}
	return nil, false
}

// ParseClients parses a comma-separated list of client IDs or "all".
func ParseClients(spec string) ([]Client, error) {
	raw := strings.TrimSpace(spec)
	if raw == "" {
		return nil, nil
	}
	if strings.EqualFold(raw, "all") {
		return All(), nil
	}
	seen := map[string]bool{}
	var out []Client
	for _, part := range strings.Split(raw, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		c, ok := ByID(part)
		if !ok {
			return nil, fmt.Errorf("unknown agent client %q. Valid clients: %s, all", part, strings.Join(AllIDs(), ", "))
		}
		if seen[c.ID()] {
			continue
		}
		seen[c.ID()] = true
		out = append(out, c)
	}
	return out, nil
}

// Detect returns every agent client detected from active session env vars,
// project markers in dirs, or user installation on this machine.
func (d Detector) Detect(dirs ...string) []Detection {
	getenv := d.Getenv
	if getenv == nil {
		getenv = os.Getenv
	}
	lookPath := d.LookPath
	if lookPath == nil {
		lookPath = exec.LookPath
	}
	homeDir := d.HomeDir
	if homeDir == nil {
		homeDir = os.UserHomeDir
	}
	home, _ := homeDir()

	var out []Detection
	for _, s := range registry {
		var reasons []string
		if hasAnyEnv(getenv, s.envVars) {
			reasons = append(reasons, "active session")
		}
		if hasAnyProjectMarker(dirs, s.projectRel) {
			reasons = append(reasons, "project config")
		}
		if hasAnyBinary(lookPath, s.binaries) || hasAnyHomeMarker(home, s.homeRel) {
			reasons = append(reasons, "installed")
		}
		if len(reasons) > 0 {
			out = append(out, Detection{Client: s.client, Reasons: reasons})
		}
	}
	return out
}

// Detect is a convenience wrapper around DefaultDetector().Detect(dirs...).
func Detect(dirs ...string) []Detection {
	return DefaultDetector().Detect(dirs...)
}

func hasAnyEnv(getenv func(string) string, names []string) bool {
	for _, k := range names {
		if strings.TrimSpace(getenv(k)) != "" {
			return true
		}
	}
	return false
}

func hasAnyProjectMarker(dirs, rels []string) bool {
	for _, dir := range dirs {
		if dir == "" {
			continue
		}
		for _, rel := range rels {
			if _, err := os.Stat(filepath.Join(dir, rel)); err == nil {
				return true
			}
		}
	}
	return false
}

func hasAnyBinary(lookPath func(string) (string, error), bins []string) bool {
	for _, b := range bins {
		if _, err := lookPath(b); err == nil {
			return true
		}
	}
	return false
}

func hasAnyHomeMarker(home string, rels []string) bool {
	if home == "" {
		return false
	}
	for _, rel := range rels {
		if _, err := os.Stat(filepath.Join(home, rel)); err == nil {
			return true
		}
	}
	return false
}
