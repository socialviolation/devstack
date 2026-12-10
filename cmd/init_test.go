package cmd

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"github.com/socialviolation/devstack/internal/workspace"
)

func readString(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return string(data)
}

func readMCPEnv(t *testing.T, mcpFile string) map[string]string {
	t.Helper()
	data, err := os.ReadFile(mcpFile)
	if err != nil {
		t.Fatalf("read %s: %v", mcpFile, err)
	}
	var cfg struct {
		McpServers map[string]struct {
			Env map[string]string `json:"env"`
		} `json:"mcpServers"`
	}
	if err := json.Unmarshal(data, &cfg); err != nil {
		t.Fatalf("unmarshal %s: %v", mcpFile, err)
	}
	return cfg.McpServers["devstack"].Env
}

func TestWriteMCPJsonOmitsMachineEnvAndIsIdentical(t *testing.T) {
	dir1 := t.TempDir()
	dir2 := t.TempDir()
	f1 := filepath.Join(dir1, ".mcp.json")
	f2 := filepath.Join(dir2, ".mcp.json")

	if err := writeMCPJson(f1, "api"); err != nil {
		t.Fatalf("writeMCPJson(f1): %v", err)
	}
	if err := writeMCPJson(f2, "api"); err != nil {
		t.Fatalf("writeMCPJson(f2): %v", err)
	}

	env := readMCPEnv(t, f1)
	if _, ok := env["DEVSTACK_WORKSPACE"]; ok {
		t.Fatalf("env still contains DEVSTACK_WORKSPACE: %#v", env)
	}
	if _, ok := env["DEVSTACK_DAEMON_PORT"]; ok {
		t.Fatalf("env still contains DEVSTACK_DAEMON_PORT: %#v", env)
	}
	if env["DEVSTACK_DEFAULT_SERVICE"] != "api" {
		t.Fatalf("DEVSTACK_DEFAULT_SERVICE = %q, want %q", env["DEVSTACK_DEFAULT_SERVICE"], "api")
	}

	d1, _ := os.ReadFile(f1)
	d2, _ := os.ReadFile(f2)
	if string(d1) != string(d2) {
		t.Fatalf(".mcp.json differs between two service dirs:\n--- f1 ---\n%s\n--- f2 ---\n%s", d1, d2)
	}
}

// setupBaseAndSiblingStack registers a base workspace and a sibling feature
// stack in a temp registry, and returns their roots and the base service dir.
func setupBaseAndSiblingStack(t *testing.T) (baseRoot, stackRoot, baseServiceDir string) {
	t.Helper()
	tmpHome := t.TempDir()
	t.Setenv("HOME", tmpHome)

	baseRoot = filepath.Join(tmpHome, "dev", "navexa")
	stackRoot = filepath.Join(tmpHome, "dev", "navexa--stack")
	baseServiceDir = filepath.Join(baseRoot, "api")
	stackServiceDir := filepath.Join(stackRoot, "api")

	for _, d := range []string{baseServiceDir, stackServiceDir} {
		if err := os.MkdirAll(d, 0755); err != nil {
			t.Fatalf("mkdir %s: %v", d, err)
		}
	}

	writeFile(t, filepath.Join(baseRoot, "devstack.workspace.yaml"), `version: 1
workspace:
  name: navexa
  repoDiscovery:
    mode: explicit
    repos:
      - ./api
`)
	writeFile(t, filepath.Join(baseServiceDir, "devstack.service.yaml"), `version: 1
service:
  name: api
runtime:
  run:
    command: go run .
`)

	if err := workspace.Register(workspace.Workspace{Name: "navexa", Path: baseRoot, TiltPort: 10350}); err != nil {
		t.Fatalf("register base: %v", err)
	}
	if err := workspace.Register(workspace.Workspace{Name: "navexa--stack", Path: stackRoot, TiltPort: 10360}); err != nil {
		t.Fatalf("register stack: %v", err)
	}
	return baseRoot, stackRoot, baseServiceDir
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

// The core property: the committed .mcp.json is generated in the base checkout,
// but an agent that starts the MCP server from inside a sibling stack worktree
// (with DEVSTACK_WORKSPACE unset) must resolve to the stack's port, not base's.
func TestServeResolvesStackPortFromCwd(t *testing.T) {
	_, stackRoot, baseServiceDir := setupBaseAndSiblingStack(t)

	mcpFile := filepath.Join(baseServiceDir, ".mcp.json")
	if err := writeMCPJson(mcpFile, "api"); err != nil {
		t.Fatalf("writeMCPJson: %v", err)
	}
	env := readMCPEnv(t, mcpFile)

	t.Chdir(filepath.Join(stackRoot, "api"))

	ws := resolveServeWorkspace(env["DEVSTACK_WORKSPACE"])
	if ws.TiltPort != 10360 {
		t.Fatalf("resolved TiltPort = %d, want 10360 (the stack's port, not base's 10350)", ws.TiltPort)
	}
	if ws.Name != "navexa--stack" {
		t.Fatalf("resolved workspace = %q, want navexa--stack", ws.Name)
	}
}

// A deliberately set DEVSTACK_WORKSPACE still overrides cwd detection: the value
// baked into old committed .mcp.json files therefore keeps working.
func TestServeWorkspaceOverrideWins(t *testing.T) {
	baseRoot, stackRoot, _ := setupBaseAndSiblingStack(t)

	t.Chdir(filepath.Join(stackRoot, "api"))

	ws := resolveServeWorkspace(baseRoot)
	if ws.TiltPort != 10350 {
		t.Fatalf("override resolved TiltPort = %d, want 10350 (base)", ws.TiltPort)
	}
	if ws.Name != "navexa" {
		t.Fatalf("override resolved workspace = %q, want navexa", ws.Name)
	}
}

const staleMCPJson = `{
  "mcpServers": {
    "devstack": {
      "type": "stdio",
      "command": "devstack",
      "args": ["serve", "--transport=stdio"],
      "env": {
        "DEVSTACK_WORKSPACE": "/home/nick/dev/navexa",
        "DEVSTACK_DAEMON_PORT": "10350",
        "DEVSTACK_DEFAULT_SERVICE": "api"
      }
    }
  }
}
`

// A .mcp.json committed before the machine-specific env was dropped still bakes
// in an absolute workspace path; a refresh must rewrite it, not leave it stale.
func TestRunInitAllRefreshesStaleMCPJson(t *testing.T) {
	baseRoot, _, baseServiceDir := setupBaseAndSiblingStack(t)
	mcpFile := filepath.Join(baseServiceDir, ".mcp.json")
	writeFile(t, mcpFile, staleMCPJson)

	t.Chdir(baseRoot)
	if err := runInitAll(false); err != nil {
		t.Fatalf("runInitAll: %v", err)
	}

	assertMCPJsonDebaked(t, mcpFile)
}

func TestRunInitRefreshRefreshesStaleMCPJson(t *testing.T) {
	_, _, baseServiceDir := setupBaseAndSiblingStack(t)
	mcpFile := filepath.Join(baseServiceDir, ".mcp.json")
	writeFile(t, mcpFile, staleMCPJson)

	t.Chdir(baseServiceDir)
	if err := runInitRefresh(&cobra.Command{}, hookOptions{}); err != nil {
		t.Fatalf("runInitRefresh: %v", err)
	}

	assertMCPJsonDebaked(t, mcpFile)
}

func assertMCPJsonDebaked(t *testing.T, mcpFile string) {
	t.Helper()
	env := readMCPEnv(t, mcpFile)
	if _, ok := env["DEVSTACK_WORKSPACE"]; ok {
		t.Fatalf("stale DEVSTACK_WORKSPACE survived the refresh: %#v", env)
	}
	if _, ok := env["DEVSTACK_DAEMON_PORT"]; ok {
		t.Fatalf("stale DEVSTACK_DAEMON_PORT survived the refresh: %#v", env)
	}
	if env["DEVSTACK_DEFAULT_SERVICE"] != "api" {
		t.Fatalf("DEVSTACK_DEFAULT_SERVICE = %q, want %q", env["DEVSTACK_DEFAULT_SERVICE"], "api")
	}
}

// init writes no instructions. It removes the block an older devstack wrote,
// it keeps the text a human wrote beside it, and it deletes a file that held
// devstack content only. .mcp.json is configuration, so it stays.
func TestRunInitAllWritesNoInstructionsAndRemovesTheOldOnes(t *testing.T) {
	baseRoot, _, baseServiceDir := setupBaseAndSiblingStack(t)
	agents := filepath.Join(baseServiceDir, "AGENTS.md")
	claude := filepath.Join(baseServiceDir, "CLAUDE.md")
	writeFile(t, agents, "# api\n\nMine, and it stays.\n\n"+
		agentsSentinelBegin+"\ngenerated instructions\n"+agentsSentinelEnd+"\n")
	writeFile(t, claude, agentsSentinelBegin+"\na pointer block\n"+agentsSentinelEnd+"\n")

	t.Chdir(baseRoot)
	if err := runInitAll(false); err != nil {
		t.Fatalf("runInitAll: %v", err)
	}

	got := readString(t, agents)
	if strings.Contains(got, agentsSentinelBegin) || strings.Contains(got, "generated instructions") {
		t.Errorf("init left generated instructions in AGENTS.md:\n%s", got)
	}
	if !strings.Contains(got, "Mine, and it stays.") {
		t.Errorf("init lost the text a human wrote:\n%s", got)
	}
	if _, err := os.Stat(claude); !os.IsNotExist(err) {
		t.Errorf("CLAUDE.md held devstack content only, so it must be gone (stat err = %v)", err)
	}
	if _, err := os.Stat(filepath.Join(baseServiceDir, ".mcp.json")); err != nil {
		t.Errorf(".mcp.json is configuration and must stay: %v", err)
	}
}

// devstack never created these files, so a refresh must not create one either.
func TestRunInitAllCreatesNoInstructionFile(t *testing.T) {
	baseRoot, _, baseServiceDir := setupBaseAndSiblingStack(t)

	t.Chdir(baseRoot)
	if err := runInitAll(false); err != nil {
		t.Fatalf("runInitAll: %v", err)
	}

	for _, dir := range []string{baseRoot, baseServiceDir} {
		for _, f := range contentFiles(dir) {
			if _, err := os.Stat(f.Path); !os.IsNotExist(err) {
				t.Errorf("init created %s (stat err = %v)", f.Path, err)
			}
		}
	}
}
