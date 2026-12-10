package agentclient

import (
	"encoding/json"
	"fmt"
	"strings"
)

// FormatPrime encodes a prime briefing in the hook output format that the named
// agent client expects.
func FormatPrime(format, body string) ([]byte, error) {
	switch strings.ToLower(strings.TrimSpace(format)) {
	case "", "plain", "codex", "opencode":
		return []byte(body + "\n"), nil
	case "claude", "claude-code", "gemini", "gemini-cli":
		return marshalLine(map[string]any{
			"hookSpecificOutput": map[string]any{
				"hookEventName":     "SessionStart",
				"additionalContext": body,
			},
		})
	case "cursor":
		return marshalLine(map[string]any{
			"additional_context": body,
		})
	case "antigravity", "agy":
		return marshalLine(map[string]any{
			"injectSteps": []any{
				map[string]any{
					"systemMessage": map[string]any{
						"systemMessage": body,
					},
				},
			},
		})
	default:
		return nil, fmt.Errorf("unknown prime format %q. Valid formats: plain, claude, cursor, gemini, codex, antigravity, opencode", format)
	}
}

func marshalLine(v any) ([]byte, error) {
	data, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	return append(data, '\n'), nil
}
