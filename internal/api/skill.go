package api

import (
	"fmt"
	"net/http"
	"strings"

	"github.com/Lipford-Dutch/penciled/internal/config"
)

func (h *Handler) handleSkillMD(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", "GET")
		writeProblem(w, problem(http.StatusMethodNotAllowed, CodeMethodNotAllowed, ""))
		return
	}
	tok, err := h.ops.GetToken(r.Context(), callerFrom(r))
	if err != nil {
		writeProblem(w, h.fromError(err))
		return
	}
	baseURL := "http://127.0.0.1:3003"
	if cfg, err := config.LoadConfig(h.dataDir); err == nil && cfg.Server.BaseURL != "" {
		baseURL = cfg.Server.BaseURL
	}
	mcpURL := baseURL + "/mcp"
	apiURL := baseURL + "/api/v1"

	var b strings.Builder
	fmt.Fprintf(&b, "# penciled Agent Onboarding\n\n")
	fmt.Fprintf(&b, "You are connected to a penciled scheduling server at `%s`.\n\n", baseURL)
	fmt.Fprintf(&b, "- **Token:** `%s` (`%s`)\n", tok.Name, tok.Hint)
	fmt.Fprintf(&b, "- **Scopes:** `%s`\n", strings.Join(tok.Scopes, "`, `"))
	fmt.Fprintf(&b, "- **MCP endpoint (Streamable HTTP):** `%s`\n", mcpURL)
	fmt.Fprintf(&b, "- **REST API base:** `%s`\n", apiURL)
	fmt.Fprintf(&b, "- **OpenAPI 3.1 spec:** `%s/openapi.json`\n\n", apiURL)

	fmt.Fprintf(&b, "Store your token in an environment variable first (never commit it to a repo):\n\n")
	fmt.Fprintf(&b, "```bash\nexport PENCILED_TOKEN=\"pen_v1_...\"\n```\n\n")

	fmt.Fprintf(&b, "## Claude Code\n\n")
	fmt.Fprintf(&b, "```bash\nclaude mcp add --transport http penciled %s \\\n  --header \"Authorization: Bearer ${PENCILED_TOKEN}\"\n```\n\n", mcpURL)
	fmt.Fprintf(&b, "Or in `.mcp.json`:\n\n")
	fmt.Fprintf(&b, "```json\n{\n  \"mcpServers\": {\n    \"penciled\": {\n      \"type\": \"http\",\n      \"url\": \"%s\",\n      \"headers\": {\n        \"Authorization\": \"Bearer ${PENCILED_TOKEN}\"\n      }\n    }\n  }\n}\n```\n\n", mcpURL)

	fmt.Fprintf(&b, "## Codex\n\n")
	fmt.Fprintf(&b, "```bash\ncodex mcp add penciled --url %s --bearer-token-env-var PENCILED_TOKEN\n```\n\n", mcpURL)
	fmt.Fprintf(&b, "Or in `~/.codex/config.toml`:\n\n")
	fmt.Fprintf(&b, "```toml\n[mcp_servers.penciled]\nurl = \"%s\"\nbearer_token_env_var = \"PENCILED_TOKEN\"\n```\n\n", mcpURL)

	fmt.Fprintf(&b, "## Antigravity\n\n")
	fmt.Fprintf(&b, "Add to `mcp_config.json`:\n\n")
	fmt.Fprintf(&b, "```json\n{\n  \"mcpServers\": {\n    \"penciled\": {\n      \"serverUrl\": \"%s\",\n      \"headers\": {\n        \"Authorization\": \"Bearer ${PENCILED_TOKEN}\"\n      }\n    }\n  }\n}\n```\n\n", mcpURL)

	fmt.Fprintf(&b, "## Cursor\n\n")
	fmt.Fprintf(&b, "Add to `.cursor/mcp.json`:\n\n")
	fmt.Fprintf(&b, "```json\n{\n  \"mcpServers\": {\n    \"penciled\": {\n      \"url\": \"%s\",\n      \"headers\": {\n        \"Authorization\": \"Bearer ${PENCILED_TOKEN}\"\n      }\n    }\n  }\n}\n```\n\n", mcpURL)

	fmt.Fprintf(&b, "## Generic MCP Clients & Local Stdio\n\n")
	fmt.Fprintf(&b, "- **Streamable HTTP:** POST JSON-RPC 2.0 requests to `%s` with `Content-Type: application/json` and `Authorization: Bearer $PENCILED_TOKEN`.\n", mcpURL)
	fmt.Fprintf(&b, "- **Local stdio (same machine):** run `penciled mcp --data <dir>` (optionally `--scope read,book`).\n\n")

	fmt.Fprintf(&b, "## MCP Tools\n\n")
	fmt.Fprintf(&b, "| Tool | Scope | Purpose |\n")
	fmt.Fprintf(&b, "|---|---|---|\n")
	fmt.Fprintf(&b, "| `get_token` | any | Inspect the calling token's name and scopes |\n")
	fmt.Fprintf(&b, "| `list_event_types` | `read` | List all configured event types |\n")
	fmt.Fprintf(&b, "| `get_event_type` | `read` | Get one event type by slug |\n")
	fmt.Fprintf(&b, "| `list_slots` | `read` | Find open slots (pass `postal_code` for visit types) |\n")
	fmt.Fprintf(&b, "| `list_bookings` | `read` | List upcoming or all bookings |\n")
	fmt.Fprintf(&b, "| `get_booking` | `read` | Get one booking by ID |\n")
	fmt.Fprintf(&b, "| `get_day_sheet` | `read` | Get one day's jobs in order with travel times |\n")
	fmt.Fprintf(&b, "| `create_booking` | `book` | Book an open slot (supports `idempotency_key`) |\n")
	fmt.Fprintf(&b, "| `reschedule_booking` | `book` | Move a booking to another open slot |\n")
	fmt.Fprintf(&b, "| `cancel_booking` | `book` | Cancel a booking (idempotent) |\n\n")

	fmt.Fprintf(&b, "## MCP Resources\n\n")
	fmt.Fprintf(&b, "- `penciled://types` — all event types (`read`)\n")
	fmt.Fprintf(&b, "- `penciled://day/today` (or `penciled://day/{date}`) — day sheet (`read`)\n")
	fmt.Fprintf(&b, "- `penciled://bookings/upcoming` — upcoming confirmed bookings (`read`)\n\n")

	fmt.Fprintf(&b, "## Safety Notes\n\n")
	fmt.Fprintf(&b, "- Always check `list_slots` before `create_booking` or `reschedule_booking`; `start` must match an offered RFC 3339 slot start.\n")
	fmt.Fprintf(&b, "- For visit types (`needs_address: true`), include `phone`, `street`, `city`, and `postal_code`.\n")
	fmt.Fprintf(&b, "- If the event type lists several `meetings`, ask how the customer would like to meet and pass `meeting`; `we_call` also needs `phone`.\n")
	fmt.Fprintf(&b, "- If the event type lists `questions`, ask them and pass `answers` keyed by question id (required ones must be answered; a choice must be one of its `options`; a checkbox is `yes` or `no`).\n")
	fmt.Fprintf(&b, "- Pass a unique `idempotency_key` on `create_booking` so retries never double-book.\n")
	fmt.Fprintf(&b, "- Visitor cancel/reschedule secrets are never exposed via API or MCP.\n")

	w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(b.String()))
}
