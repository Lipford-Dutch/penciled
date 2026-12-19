package mcp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/Lipford-Dutch/penciled/internal/booking"
	"github.com/Lipford-Dutch/penciled/internal/ops"
)

const maxRequestBody = 1 << 20 // 1 MiB

// Options configures an MCP Server. Zero values pick sensible defaults.
type Options struct {
	Now     func() time.Time                 // defaults to time.Now
	Logf    func(format string, args ...any) // defaults to log.Printf
	Version string                           // server version reported in initialize
}

// Server serves MCP over Streamable HTTP (POST /mcp) and stdio.
type Server struct {
	ops     *ops.Service
	logf    func(format string, args ...any)
	version string
}

// New builds an MCP Server backed by svc.
func New(svc *booking.Service, opts Options) *Server {
	logf := opts.Logf
	if logf == nil {
		logf = log.Printf
	}
	ver := strings.TrimSpace(opts.Version)
	if ver == "" {
		ver = "dev"
	}
	return &Server{
		ops:     ops.New(svc, ops.Options{Now: opts.Now, Logf: logf}),
		logf:    logf,
		version: ver,
	}
}

// ServeHTTP serves the Streamable HTTP MCP endpoint at POST /mcp.
// Authentication uses Authorization: Bearer pen_v1_... only — never cookies.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.URL.Path != "/mcp" {
		writeHTTPProblem(w, http.StatusNotFound, "not_found", "MCP endpoint is POST /mcp")
		return
	}

	caller, ok := s.authenticate(w, r)
	if !ok {
		return
	}

	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		writeHTTPProblem(w, http.StatusMethodNotAllowed, "method_not_allowed", "send JSON-RPC 2.0 requests via POST /mcp")
		return
	}

	if ct := r.Header.Get("Content-Type"); ct != "" && !strings.HasPrefix(strings.ToLower(ct), "application/json") {
		writeHTTPProblem(w, http.StatusUnsupportedMediaType, "bad_request", "send the body as application/json")
		return
	}

	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxRequestBody))
	if err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			writeHTTPProblem(w, http.StatusRequestEntityTooLarge, "bad_request", "request body is too large")
			return
		}
		writeHTTPProblem(w, http.StatusBadRequest, "bad_request", "could not read request body")
		return
	}

	resp, hasResp := s.HandleMessage(r.Context(), caller, body)
	if !hasResp {
		w.WriteHeader(http.StatusAccepted)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(resp)
	_, _ = w.Write([]byte("\n"))
}

// ServeStdio reads newline-delimited JSON-RPC 2.0 messages from in and writes
// newline-delimited responses to out until EOF or ctx cancellation.
func (s *Server) ServeStdio(ctx context.Context, caller ops.Caller, in io.Reader, out io.Writer) error {
	reader := bufio.NewReader(in)
	for {
		select {
		case <-ctx.Done():
			return nil
		default:
		}
		line, err := reader.ReadBytes('\n')
		trimmed := bytes.TrimSpace(line)
		if len(trimmed) > 0 {
			if resp, ok := s.HandleMessage(ctx, caller, trimmed); ok {
				if _, werr := out.Write(append(resp, '\n')); werr != nil {
					return werr
				}
			}
		}
		if err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			return err
		}
	}
}

func (s *Server) authenticate(w http.ResponseWriter, r *http.Request) (ops.Caller, bool) {
	deny := func(detail string) (ops.Caller, bool) {
		w.Header().Set("WWW-Authenticate", `Bearer realm="penciled"`)
		writeHTTPProblem(w, http.StatusUnauthorized, "unauthorized", detail)
		return ops.Caller{}, false
	}
	scheme, raw, found := strings.Cut(r.Header.Get("Authorization"), " ")
	if !found || !strings.EqualFold(scheme, "Bearer") {
		return deny(`send an API token as "Authorization: Bearer pen_v1_..."; make one at /admin/tokens or with penciled tokens create`)
	}
	c, err := s.ops.Authenticate(r.Context(), strings.TrimSpace(raw))
	if errors.Is(err, ops.ErrUnauthorized) {
		return deny(ops.ErrUnauthorized.Error())
	}
	if err != nil {
		s.logf("penciled: mcp: auth: %v", err)
		writeHTTPProblem(w, http.StatusInternalServerError, "internal", "")
		return ops.Caller{}, false
	}
	return c, true
}

func writeHTTPProblem(w http.ResponseWriter, status int, code, detail string) {
	w.Header().Set("Content-Type", "application/problem+json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"type":   "about:blank",
		"title":  http.StatusText(status),
		"status": status,
		"code":   code,
		"detail": detail,
	})
}

// HandleMessage processes one JSON-RPC 2.0 message for caller.
// It returns (nil, false) for notifications (requests without an id).
func (s *Server) HandleMessage(ctx context.Context, caller ops.Caller, raw []byte) ([]byte, bool) {
	var req rpcRequest
	if err := json.Unmarshal(raw, &req); err != nil {
		return mustMarshal(rpcResponse{
			JSONRPC: "2.0",
			ID:      json.RawMessage("null"),
			Error:   &rpcError{Code: codeParseError, Message: "parse error: " + err.Error()},
		}), true
	}

	isNotification := len(bytes.TrimSpace(req.ID)) == 0
	if req.JSONRPC != "2.0" || strings.TrimSpace(req.Method) == "" {
		if isNotification {
			return nil, false
		}
		return mustMarshal(rpcResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Error:   &rpcError{Code: codeInvalidRequest, Message: "invalid JSON-RPC 2.0 request"},
		}), true
	}

	// Notifications produce no response.
	if isNotification || strings.HasPrefix(req.Method, "notifications/") {
		return nil, false
	}

	result, rpcErr := s.dispatch(ctx, caller, req.Method, req.Params)
	resp := rpcResponse{
		JSONRPC: "2.0",
		ID:      req.ID,
		Result:  result,
		Error:   rpcErr,
	}
	return mustMarshal(resp), true
}

func (s *Server) dispatch(ctx context.Context, caller ops.Caller, method string, params json.RawMessage) (any, *rpcError) {
	switch method {
	case "initialize":
		var p initializeParams
		if len(bytes.TrimSpace(params)) > 0 {
			_ = json.Unmarshal(params, &p)
		}
		proto := defaultProtocolVersion
		if slices.Contains(supportedProtocolVersions, p.ProtocolVersion) {
			proto = p.ProtocolVersion
		}
		return initializeResult{
			ProtocolVersion: proto,
			Capabilities: serverCapabilities{
				Tools:     &listChangedCap{ListChanged: false},
				Resources: &resourcesCap{Subscribe: false, ListChanged: false},
				Prompts:   &listChangedCap{ListChanged: false},
			},
			ServerInfo: serverInfo{
				Name:    "penciled",
				Version: s.version,
			},
			Instructions: "Use list_event_types and list_slots (pass postal_code for visit types) before create_booking or reschedule_booking. Pass a unique idempotency_key on create_booking so retries never double-book.",
		}, nil

	case "ping":
		return map[string]any{}, nil

	case "tools/list":
		defs := s.toolDefs()
		tools := make([]Tool, len(defs))
		for i, d := range defs {
			tools[i] = d.tool
		}
		return map[string]any{"tools": tools}, nil

	case "tools/call":
		var p callToolParams
		if err := json.Unmarshal(params, &p); err != nil || strings.TrimSpace(p.Name) == "" {
			return nil, &rpcError{Code: codeInvalidParams, Message: "tools/call requires a tool name"}
		}
		return s.callTool(ctx, caller, p.Name, p.Arguments)

	case "resources/list":
		return map[string]any{"resources": s.resources()}, nil

	case "resources/templates/list":
		return map[string]any{"resourceTemplates": s.resourceTemplates()}, nil

	case "resources/read":
		var p readResourceParams
		if err := json.Unmarshal(params, &p); err != nil || strings.TrimSpace(p.URI) == "" {
			return nil, &rpcError{Code: codeInvalidParams, Message: "resources/read requires a uri"}
		}
		return s.readResource(ctx, caller, p.URI)

	case "prompts/list":
		return map[string]any{"prompts": s.prompts()}, nil

	case "prompts/get":
		var p getPromptParams
		if err := json.Unmarshal(params, &p); err != nil || strings.TrimSpace(p.Name) == "" {
			return nil, &rpcError{Code: codeInvalidParams, Message: "prompts/get requires a prompt name"}
		}
		return s.getPrompt(p.Name, p.Arguments)

	default:
		return nil, &rpcError{Code: codeMethodNotFound, Message: "method not found: " + method}
	}
}

func mustMarshal(v any) []byte {
	b, err := json.Marshal(v)
	if err != nil {
		return []byte(`{"jsonrpc":"2.0","id":null,"error":{"code":-32603,"message":"internal marshal error"}}`)
	}
	return b
}
