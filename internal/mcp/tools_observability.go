package mcp

import (
	"context"
	"fmt"
	"strings"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"

	"github.com/socialviolation/devstack/internal/config"
	"github.com/socialviolation/devstack/internal/observability"
	"github.com/socialviolation/devstack/internal/otel"
	"github.com/socialviolation/devstack/internal/telemetry"
	"github.com/socialviolation/devstack/internal/workspace"
)

// registerObservabilityTool exposes read + write control over the workspace's
// OTEL configuration. It is always registered for local environments — even when
// observability is disabled — so an agent can discover the capability and turn it
// on. The trace-query tool (investigate) remains gated on it being enabled;
// per-service telemetry evidence is reported by this tool's status action.
func registerObservabilityTool(mcpServer *server.MCPServer, ws *workspace.Workspace, workspacePath string) {
	tool := mcp.NewTool("observability",
		mcp.WithDescription("Inspect or configure this workspace's OpenTelemetry (OTEL) setup.\n"+
			"Actions: 'status' (read-only: enabled state, backend, collector status, OTLP ports, and per-service span evidence over the last 15m), "+
			"'variants' (read-only: every service/stack/env reporting to the backend in the last 15m, including undeclared names; stack \"shared\" = shared set), "+
			"'config_on'/'config_off'/'config_set' (write workspace manifest only; start/stop the collector via `devstack otel start|stop` in a shell). "+
			"After config_on, start the collector and restart the MCP server so the investigate tool registers."),
		mcp.WithReadOnlyHintAnnotation(false),
		mcp.WithDestructiveHintAnnotation(false),
		mcp.WithIdempotentHintAnnotation(true),
		mcp.WithOpenWorldHintAnnotation(true),
		mcp.WithString("action", mcp.Required(),
			mcp.Description("status, variants — read only, change nothing. config_on, config_off, config_set — write workspace manifest only.")),
		mcp.WithString("backend",
			mcp.Description("Optional backend/plugin for config_on/config_set (for example 'openobserve', 'signoz', 'forwarding'; default openobserve).")),
		mcp.WithString("key",
			mcp.Description("Plugin config key for config_set (for example 'upstream', 'deployment_env'); requires value.")),
		mcp.WithString("value",
			mcp.Description("Value for the given config key.")),
	)

	mcpServer.AddTool(tool, func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		if ws == nil {
			return mcp.NewToolResultError("devstack resolved no workspace"), nil
		}
		action := strings.ToLower(req.GetString("action", ""))
		backend := req.GetString("backend", "")
		key := req.GetString("key", "")
		value := req.GetString("value", "")

		switch action {
		case "status":
			return mcp.NewToolResultText(observabilityStatus(ws, workspacePath)), nil

		case "variants":
			return mcp.NewToolResultText(observabilityVariants(ws)), nil

		case "config_on":
			if err := config.SetObservabilityEnabled(workspacePath, true); err != nil {
				return mcp.NewToolResultError(err.Error()), nil
			}
			if backend != "" {
				if err := config.SetObservabilityBackend(workspacePath, backend); err != nil {
					return mcp.NewToolResultError(err.Error()), nil
				}
			}
			return mcp.NewToolResultText("devstack turned observability on in the configuration. Nothing runs yet. To start the collector, run `devstack otel start`, or restart the workspace.\n\n" + observabilityStatus(ws, workspacePath)), nil

		case "config_off":
			if err := config.SetObservabilityEnabled(workspacePath, false); err != nil {
				return mcp.NewToolResultError(err.Error()), nil
			}
			return mcp.NewToolResultText("devstack turned observability off in the configuration. No collector starts on the next `workspace up`. A collector that runs now keeps running until `devstack otel stop`.\n\n" + observabilityStatus(ws, workspacePath)), nil

		case "config_set":
			if backend == "" && key == "" {
				return mcp.NewToolResultError("config_set needs a backend, or a key and value plugin config, or both"), nil
			}
			if backend != "" {
				if err := config.SetObservabilityBackend(workspacePath, backend); err != nil {
					return mcp.NewToolResultError(err.Error()), nil
				}
			}
			if key != "" {
				if value == "" {
					return mcp.NewToolResultError("a key also requires a value"), nil
				}
				merged := map[string]string{}
				for k, v := range ws.OtelPluginConfig {
					merged[k] = v
				}
				merged[key] = value
				if err := workspace.UpdateOtelPlugin(ws.Name, backend, merged); err != nil {
					return mcp.NewToolResultError(err.Error()), nil
				}
			}
			return mcp.NewToolResultText("Observability configured. A running collector keeps its old settings until `devstack otel stop` then `devstack otel start`.\n\n" + observabilityStatus(ws, workspacePath)), nil

		default:
			return mcp.NewToolResultError(fmt.Sprintf("unknown action %q — use status, variants, config_on, config_off, or config_set", action)), nil
		}
	})
}

// observabilityStatus renders the current OTEL config + runtime state, reading
// the manifest fresh so it reflects changes made during this session.
func observabilityStatus(ws *workspace.Workspace, workspacePath string) string {
	enabled := config.ObservabilityEnabled(workspacePath)

	backend := "none"
	if rw, err := config.ResolveWorkspace(workspacePath); err == nil && rw.Manifest != nil {
		if b := rw.Manifest.Observability.ResolvedBackend(); b != "" {
			backend = b
		}
	}

	var sb strings.Builder
	fmt.Fprintf(&sb, "enabled: %t\n", enabled)
	fmt.Fprintf(&sb, "backend: %s\n", backend)
	if !enabled {
		fmt.Fprintf(&sb, "collector: not applicable (disabled)\n")
		fmt.Fprintf(&sb, "note: enable observability to run a collector and to expose the investigate tool.\n")
		return sb.String()
	}
	fmt.Fprintf(&sb, "collector: %s\n", runningLabel(otel.CollectorRunning()))
	fmt.Fprintf(&sb, "otlp: grpc=localhost:%d http=localhost:%d\n", workspace.OTLPGRPCPort, workspace.OTLPHTTPPort)
	if upstream := ws.PluginConfig("upstream"); upstream != "" {
		fmt.Fprintf(&sb, "upstream: %s\n", upstream)
	}

	// Per-service telemetry evidence — whether signals are arriving.
	// Check this before inferring anything from missing traces or logs.
	evidenceBackend, _ := otel.BackendFor(ws)
	if statuses, err := telemetry.Status(workspacePath, evidenceBackend, telemetry.DefaultWindow); err == nil && len(statuses) > 0 {
		fmt.Fprintf(&sb, "evidence (last %s, per copy):\n", telemetry.DefaultWindow)
		fmt.Fprintf(&sb, "  confidence is one of four values.\n"+
			"    high — spans arrived, so that service is instrumented and reaches the backend.\n"+
			"    partial — logs arrived and spans did not, or a scenario mode suppresses the traces.\n"+
			"    low — the expected telemetry never arrived, or the service declares no expectations.\n"+
			"    inconclusive — there is no queryable backend, or somebody degraded the export on purpose.\n"+
			"  Only high proves instrumentation.\n")
		for _, s := range statuses {
			fmt.Fprintf(&sb, "  %s: confidence=%s spans=%d mode=%s\n", s.Service, s.Confidence, s.TraceCount, s.Mode)
			fmt.Fprintf(&sb, "    %s\n", s.Summary())
		}
	}
	return sb.String()
}

// observabilityVariants lists what the backend itself says is reporting, which
// is not the same question status answers: status walks the services this
// workspace declares, so a variant devstack holds no manifest for — another
// stack's copy, a service reporting under a name nothing matches — is only
// visible here.
func observabilityVariants(ws *workspace.Workspace) string {
	backend, err := otel.BackendFor(ws)
	if err != nil {
		return fmt.Sprintf("no queryable backend: %v\n", err)
	}
	variants, err := backend.ListVariants(context.Background(), observability.ServiceQuery{Since: telemetry.DefaultWindow})
	if err != nil {
		return fmt.Sprintf("backend query failed: %v\n", err)
	}
	return renderVariants(variants)
}

func renderVariants(variants []observability.ServiceVariant) string {
	if len(variants) == 0 {
		return fmt.Sprintf("No service reported telemetry in the last %s.\n", telemetry.DefaultWindow)
	}

	var sb strings.Builder
	fmt.Fprintf(&sb, "services that reported in the last %s:\n", telemetry.DefaultWindow)
	for _, v := range variants {
		name := v.Service
		if name == "" {
			name = v.Devstack
		}
		fmt.Fprintf(&sb, "  %s", name)
		if v.Devstack != "" && v.Devstack != v.Service {
			fmt.Fprintf(&sb, " (devstack: %s)", v.Devstack)
		}
		stack := v.Stack
		if observability.IsSharedStack(stack) {
			stack = observability.SharedStack
		}
		fmt.Fprintf(&sb, " stack=%s", stack)
		if v.Env != "" {
			fmt.Fprintf(&sb, " env=%s", v.Env)
		}
		fmt.Fprintf(&sb, " spans=%d\n", v.Spans)
	}
	return sb.String()
}

func runningLabel(running bool) string {
	if running {
		return "running"
	}
	return "stopped"
}
