package cmd

import "github.com/socialviolation/devstack/internal/agentclient"

// claudeSettingsRel is the file Claude Code reads for a project's settings.
const claudeSettingsRel = agentclient.ClaudeSettingsRel

// primeHookCommand is the command the Claude Code SessionStart hook runs.
const primeHookCommand = agentclient.ClaudePrimeCommand

// primeHookMatchers are the SessionStart events Claude Code defines.
var primeHookMatchers = agentclient.ClaudePrimeMatchers

// agentDetector is the detector devstack uses to discover agent clients.
// Tests replace it to isolate detection from the host machine.
var agentDetector = agentclient.DefaultDetector()

// ensureClaudeSessionHook merges devstack's SessionStart hook into dir's
// .claude/settings.json and reports whether it changed the file.
func ensureClaudeSessionHook(dir string) (bool, error) {
	c, _ := agentclient.ByID("claude")
	return c.EnsureHook(dir)
}

func mergePrimeHook(sessionStart []any) ([]any, bool) {
	return agentclient.MergeClaudePrimeHook(sessionStart)
}

func isPrimeCommand(cmd string) bool {
	return agentclient.IsPrimeCommand(cmd)
}
