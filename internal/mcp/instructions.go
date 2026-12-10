package mcp

// ServerInstructions is sent in the MCP initialize response so shared devstack
// concepts and invariants are stated once instead of repeated in every tool.
const ServerInstructions = `devstack manages local development services, feature stacks, shared services, environments and telemetry for this workspace.

Core rules:
- Local dev services only; service names must be exact (call 'environment' or 'status' to list them).
- A stack runs named services plus their 'needs' edges in isolated git worktrees on allocated ports. 'calls' edges do not pull services in.
- The shared set ('shared:' in devstack.workspace.yaml) runs once per workspace from the replica (detached at the default branch tip, refreshed hourly). Nothing runs from the user's checkout.
- Every 'stack' or 'name' parameter takes the stack's SHORT name (for example 'import-review', not '<workspace>--<name>'). "shared" and "base" are reserved.
- Omit 'stack' on read tools to target the shared set; omit on mutating tools to use your current stack worktree (or shared set outside a stack). HTTP agent tokens can not mutate shared services.
- Service links have the form 'service/portKey=http://localhost:<port>' (localhost only; call 'urls' for remote addresses).
- Lifecycle hooks fire automatically on stack/service events and may affect external state; inspect with hooks(action="list") before creating or removing a stack.
`
