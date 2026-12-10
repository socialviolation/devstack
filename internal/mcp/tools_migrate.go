package mcp

import (
	"context"
	"fmt"
	"strings"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"

	"github.com/socialviolation/devstack/internal/migrate"
	"github.com/socialviolation/devstack/internal/workspace"
)

// registerMigrateTool exposes the migrations to an agent. The report of a run
// ends with a NEXT block that is addressed to an agent, and until this tool
// existed the only way to produce that block was a shell.
//
// It renders through migrate.Sweep, which is the same call the CLI makes, so
// the two surfaces can not report one machine differently.
func registerMigrateTool(mcpServer *server.MCPServer, ws *workspace.Workspace, patches []migrate.Patch) {
	tool := mcp.NewTool("migrate",
		mcp.WithDescription("Preview or run devstack.workspace.yaml configuration migrations across all workspaces on this machine (builds no replica).\n"+
			"action=\"list\" reads only. action=\"run\" applies pending migrations (writes .mcp.json and hook configs, strips legacy devstack blocks, bumps manifest version). "+
			"devstack does not own the service repositories and does not commit or push; refuses uncommitted stripped files unless force=true. Follow any NEXT block.\n"+
			"action=\"shared-stacks\" previews (or applies with apply=true) converting this workspace to the shared set and small stacks, backing up edited files first. Mirrors 'devstack migrate'."),
		mcp.WithString("action", mcp.Required(),
			mcp.Description("\"list\" reads only and changes nothing. \"run\" writes and deletes files across repositories. \"shared-stacks\" previews or converts this workspace to shared stacks (changes nothing without apply=true).")),
		mcp.WithBoolean("force",
			mcp.Description("Apply action=\"run\" even when a file to strip/delete has uncommitted git changes (those changes will be lost).")),
		mcp.WithBoolean("apply",
			mcp.Description("For action=\"shared-stacks\": write changes (default false = dry run).")),
		mcp.WithString("shared",
			mcp.Description("For action=\"shared-stacks\": comma-separated shared services to write to shared:.")),
		mcp.WithString("needs",
			mcp.Description("For action=\"shared-stacks\": comma-separated svc=dep edges to mark as needs.")),
		mcp.WithReadOnlyHintAnnotation(false),
		mcp.WithDestructiveHintAnnotation(true),
		mcp.WithIdempotentHintAnnotation(true),
		mcp.WithOpenWorldHintAnnotation(false),
	)

	mcpServer.AddTool(tool, func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		action := request.GetString("action", "")
		var run bool
		switch action {
		case "list":
		case "run":
			run = true
		case "shared-stacks":
			return migrateSharedStacks(ws, request), nil
		default:
			return mcp.NewToolResultError(fmt.Sprintf("unknown action %q — use \"list\", \"run\" or \"shared-stacks\"", action)), nil
		}

		all, err := migrate.Workspaces()
		if err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}
		var sb strings.Builder
		if err := migrate.Sweep(&sb, patches, all, run, request.GetBool("force", false)); err != nil {
			return mcp.NewToolResultError(strings.TrimRight(sb.String(), "\n") + "\n" + err.Error()), nil
		}
		return mcp.NewToolResultText(sb.String()), nil
	})
}

func migrateSharedStacks(ws *workspace.Workspace, request mcp.CallToolRequest) *mcp.CallToolResult {
	if ws == nil {
		return mcp.NewToolResultError("devstack resolved no workspace, so it can not migrate one")
	}
	opts := migrate.SharedStacksOptions{Apply: request.GetBool("apply", false)}
	if raw, ok := request.GetArguments()["shared"]; ok && raw != nil {
		opts.Shared = migrate.SplitNames(fmt.Sprintf("%v", raw))
	}
	needs, err := migrate.ParseNeeds(migrate.SplitNames(request.GetString("needs", "")))
	if err != nil {
		return mcp.NewToolResultError(err.Error())
	}
	opts.Needs = needs
	var sb strings.Builder
	if err := migrate.SharedStacks(&sb, ws, opts); err != nil {
		return mcp.NewToolResultError(strings.TrimRight(sb.String(), "\n") + "\n" + err.Error())
	}
	return mcp.NewToolResultText(sb.String())
}
