package mcp

import (
	"context"
	"fmt"
	"strings"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"

	"github.com/socialviolation/devstack/internal/config"
	"github.com/socialviolation/devstack/internal/hooks"
	"github.com/socialviolation/devstack/internal/workspace"
)

func registerHooksTool(mcpServer *server.MCPServer, ws *workspace.Workspace) {
	tool := mcp.NewTool("hooks",
		mcp.WithDescription("Inspect or test workspace/service lifecycle hooks (declared in devstack.workspace.yaml or service manifests).\n"+
			"action=\"list\" shows declared hooks, events ("+strings.Join(config.HookEvents(), ", ")+"), error policies and commands. "+
			"action=\"run\" fires an event's hooks without performing the lifecycle action (useful for testing or retrying failed setup provisioning). "+
			"Normal lifecycle tools fire their own hooks automatically. Setup hook failures leave the resource unprovisioned; teardown failures are reported and skipped (stack.destroy can not be retried — clean up external state using the printed URLs)."),
		mcp.WithString("action",
			mcp.Enum("list", "run"),
			mcp.Description("\"list\" (default) lists declared hooks and commands. \"run\" fires an event's hooks without the lifecycle action.")),
		mcp.WithString("event",
			mcp.Enum(config.HookEvents()...),
			mcp.Description("Lifecycle event name. Required for action=\"run\"; optional filter for action=\"list\".")),
		mcp.WithString("stack",
			mcp.Description("Stack SHORT name to resolve ${self...} port references against. Omit for workspace/shared ports.")),
		mcp.WithString("services",
			mcp.Description("Comma-separated service names for action=\"run\" (default: stack members or all workspace services).")),
		mcp.WithReadOnlyHintAnnotation(false),
		mcp.WithDestructiveHintAnnotation(false),
		mcp.WithIdempotentHintAnnotation(false),
		mcp.WithOpenWorldHintAnnotation(true),
	)

	mcpServer.AddTool(tool, func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		if ws == nil {
			return mcp.NewToolResultError("devstack resolved no workspace for hooks"), nil
		}
		action := strings.TrimSpace(request.GetString("action", "list"))
		if action == "" {
			action = "list"
		}
		stackName := strings.TrimSpace(request.GetString("stack", ""))
		event := strings.TrimSpace(request.GetString("event", ""))
		if event != "" && !isHookEvent(event) {
			return mcp.NewToolResultError(fmt.Sprintf("unknown event %q. Known events: %s", event, strings.Join(config.HookEvents(), ", "))), nil
		}

		switch action {
		case "list":
			return hooksList(ws, stackName, event)
		case "run":
			if event == "" {
				return mcp.NewToolResultError(fmt.Sprintf("action=\"run\" needs an event. Pass one of: %s", strings.Join(config.HookEvents(), ", "))), nil
			}
			return hooksRun(ws, stackName, event, splitServices(request.GetString("services", "")))
		default:
			return mcp.NewToolResultError(fmt.Sprintf("unknown action %q. Use \"list\" or \"run\"", action)), nil
		}
	})
}

func hooksList(ws *workspace.Workspace, stackName, eventFilter string) (*mcp.CallToolResult, error) {
	events := config.HookEvents()
	if eventFilter != "" {
		events = []string{eventFilter}
	}

	target := "workspace"
	if stackName != "" {
		target = "stack " + stackName
	}

	var sb strings.Builder
	fmt.Fprintf(&sb, "Hooks for workspace %s (%s)\n", ws.Name, target)

	total := 0
	for _, event := range events {
		ev, src, err := hooks.Context(ws, stackName, event, nil)
		if err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}
		invocations := hooks.Resolve(ev, src)
		if len(invocations) == 0 {
			continue
		}
		total += len(invocations)
		fmt.Fprintf(&sb, "\n%s\n", event)
		for _, inv := range invocations {
			fmt.Fprintf(&sb, "  %-28s declared in %s (onError=%s, timeout=%s)\n",
				inv.Label(), inv.Origin, inv.Hook.ResolvedOnError(event), inv.Hook.ResolvedTimeout())
			fmt.Fprintf(&sb, "      run: %s\n", inv.Hook.Run)
		}
	}

	if total == 0 {
		fmt.Fprintf(&sb, "\nNo hooks are declared for this workspace, so no lifecycle automation runs.\n")
		fmt.Fprintf(&sb, "Declare them in %s, where a 'services:' list can scope them, or in a service's %s.\n",
			config.WorkspaceManifestFileName, config.ServiceManifestFileName)
		fmt.Fprintf(&sb, "Events: %s\n", strings.Join(config.HookEvents(), ", "))
		return mcp.NewToolResultText(sb.String()), nil
	}

	sb.WriteString("\nA hook labelled name/service runs once for that service, with it as ${self}.\n")
	sb.WriteString("These fire on their own when you call stack_create, stack_up, stack_down, stack_rm, start or stop. Use action=\"run\" only to test one, or to retry a failure.\n")
	return mcp.NewToolResultText(sb.String()), nil
}

func hooksRun(ws *workspace.Workspace, stackName, event string, services []string) (*mcp.CallToolResult, error) {
	ev, src, err := hooks.Context(ws, stackName, event, services)
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	invocations := hooks.Resolve(ev, src)
	if len(invocations) == 0 {
		return mcp.NewToolResultText(fmt.Sprintf(
			"No hooks fire on %s for %s, so nothing ran. This is not an error. The workspace declares none for that event. To see the declared hooks, use action=\"list\".",
			event, ev.StackLabel())), nil
	}

	var out strings.Builder
	fmt.Fprintf(&out, "Fired %s for %s (services: %s)\n", event, ev.StackLabel(), strings.Join(ev.Services, ", "))
	results, runErr := hooks.Run(ev, src, &out)

	failed := 0
	for _, r := range results {
		if r.Err != nil {
			failed++
		}
	}
	fmt.Fprintf(&out, "\n%d hook(s) ran, %d failed.\n", len(results), failed)
	if runErr != nil {
		fmt.Fprintf(&out, "FAILED: %v\n", runErr)
		return mcp.NewToolResultError(out.String()), nil
	}
	return mcp.NewToolResultText(out.String()), nil
}

func isHookEvent(name string) bool {
	for _, e := range config.HookEvents() {
		if e == name {
			return true
		}
	}
	return false
}

func splitServices(s string) []string {
	var out []string
	for _, part := range strings.Split(s, ",") {
		if p := strings.TrimSpace(part); p != "" {
			out = append(out, p)
		}
	}
	return out
}
