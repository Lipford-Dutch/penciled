package web

import (
	"encoding/json"
	"net/http"

	"github.com/Lipford-Dutch/penciled/internal/config"
)

const llmsTxtBody = `# penciled

Self-hosted scheduling and booking server with a scoped REST API and MCP server.

## Discovery

- Machine-readable metadata: /.well-known/penciled.json

## Authentication

All agent endpoints require a scoped bearer token created by the owner at
/admin/tokens or with the CLI (` + "`penciled tokens create`" + `):

    Authorization: Bearer pen_v1_...

Scopes:
- read: event types, open slots, bookings, and the day sheet
- book: create, reschedule, and cancel bookings
- admin: full API access (includes read and book)

Browser cookies are never accepted on /api/ or /mcp, and visitor cancel or
reschedule secrets are never returned by agent endpoints.

## Authenticated Endpoints

- Onboarding guide (Markdown): GET /api/skill.md
- MCP server (Streamable HTTP): POST /mcp
- OpenAPI 3.1 specification: GET /api/v1/openapi.json
- REST API base: /api/v1/

## Local Stdio MCP

When running on the same host as the data folder:

    penciled mcp
`

type wellKnownDoc struct {
	Service      string             `json:"service"`
	APIVersion   string             `json:"api_version"`
	Endpoints    wellKnownEndpoints `json:"endpoints"`
	Auth         wellKnownAuth      `json:"auth"`
	MCP          wellKnownMCP       `json:"mcp"`
	Capabilities []string           `json:"capabilities"`
}

type wellKnownEndpoints struct {
	LLMsTxt string `json:"llms_txt"`
	SkillMD string `json:"skill_md"`
	OpenAPI string `json:"openapi"`
	APIBase string `json:"api_base"`
	MCP     string `json:"mcp"`
}

type wellKnownAuth struct {
	Type        string   `json:"type"`
	TokenPrefix string   `json:"token_prefix"`
	Scopes      []string `json:"scopes"`
}

type wellKnownMCP struct {
	Transport    string   `json:"transport"`
	Endpoint     string   `json:"endpoint"`
	StdioCommand string   `json:"stdio_command"`
	Resources    []string `json:"resources"`
}

func (s *Server) agentDiscoveryEnabled() bool {
	cfg, err := config.LoadConfig(s.svc.DataDir)
	if err != nil {
		return true
	}
	return cfg.Server.AgentDiscovery
}

func (s *Server) handleLLMsTxt(w http.ResponseWriter, r *http.Request) {
	if !s.agentDiscoveryEnabled() {
		s.handleNotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(llmsTxtBody))
}

func (s *Server) handleWellKnown(w http.ResponseWriter, r *http.Request) {
	if !s.agentDiscoveryEnabled() {
		s.handleNotFound(w, r)
		return
	}
	doc := wellKnownDoc{
		Service:    "penciled",
		APIVersion: "v1",
		Endpoints: wellKnownEndpoints{
			LLMsTxt: "/llms.txt",
			SkillMD: "/api/skill.md",
			OpenAPI: "/api/v1/openapi.json",
			APIBase: "/api/v1",
			MCP:     "/mcp",
		},
		Auth: wellKnownAuth{
			Type:        "bearer",
			TokenPrefix: "pen_v1_",
			Scopes:      []string{"read", "book", "admin"},
		},
		MCP: wellKnownMCP{
			Transport:    "streamable-http",
			Endpoint:     "/mcp",
			StdioCommand: "penciled mcp",
			Resources: []string{
				"penciled://types",
				"penciled://day/today",
				"penciled://bookings/upcoming",
			},
		},
		Capabilities: []string{
			"event_types",
			"slots",
			"bookings",
			"day_sheet",
		},
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	_ = enc.Encode(doc)
}
