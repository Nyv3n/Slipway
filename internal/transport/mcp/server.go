package mcp

import (
	"errors"
	"log/slog"
	"net/http"
	"strings"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"publishermcp/internal/domain"
	"publishermcp/internal/rules"
)

// maxRequestBody bounds a single MCP request. Artifacts never travel through MCP (they are streamed
// to upload links), so JSON-RPC messages stay small.
const maxRequestBody = 4 << 20

// Server is the MCP surface. Tools are thin adapters over the service layer (constitution
// Principle IV); each user story registers its tools on it.
type Server struct {
	sdk *sdk.Server
	log *slog.Logger
}

// NewServer creates the MCP server with the agent-facing instructions.
func NewServer(version string, log *slog.Logger) *Server {
	s := sdk.NewServer(&sdk.Implementation{
		Name:    "publishermcp",
		Title:   "PublisherMCP",
		Version: version,
	}, &sdk.ServerOptions{
		Instructions: rules.Instructions(),
		Logger:       log,
	})
	return &Server{sdk: s, log: log}
}

// SDK exposes the underlying server for tool registration and in-memory tests.
func (s *Server) SDK() *sdk.Server { return s.sdk }

// Handler serves MCP over Streamable HTTP in stateless mode: every call is self-contained (the
// project token travels in tool arguments), so no session affinity or server-side session state is
// needed. Responses are plain JSON rather than SSE streams.
func (s *Server) Handler() http.Handler {
	return sdk.NewStreamableHTTPHandler(func(*http.Request) *sdk.Server { return s.sdk }, &sdk.StreamableHTTPOptions{
		Stateless:           true,
		JSONResponse:        true,
		Logger:              s.log,
		MaxRequestBodyBytes: maxRequestBody,
	})
}

// toolProblem is the structured error content returned to agents; it mirrors the REST problem.
type toolProblem struct {
	Error      string `json:"error"`
	Detail     string `json:"detail"`
	Field      string `json:"field,omitempty"`
	Rule       string `json:"rule,omitempty"`
	Value      string `json:"value,omitempty"`
	Suggestion string `json:"suggestion,omitempty"`
}

// ToolError converts err into a tool result with isError set. Domain errors keep their rule, value
// and suggestion so the model can correct its call; other errors are reported generically.
func ToolError(err error) *sdk.CallToolResult {
	var de *domain.Error
	if !errors.As(err, &de) {
		de = &domain.Error{Code: domain.ProblemInternal, Detail: "An internal error occurred; retrying later may help."}
	}
	p := toolProblem{Error: de.Code, Detail: de.Detail, Field: de.Field, Rule: de.Rule, Value: de.Value, Suggestion: de.Suggestion}

	var b strings.Builder
	b.WriteString("Error ")
	b.WriteString(de.Code)
	if de.Rule != "" {
		b.WriteString(" (rule ")
		b.WriteString(de.Rule)
		b.WriteString(")")
	}
	b.WriteString(": ")
	b.WriteString(de.Detail)
	if de.Value != "" {
		b.WriteString("\nSubmitted value: ")
		b.WriteString(de.Value)
	}
	if de.Suggestion != "" {
		b.WriteString("\nSuggested value: ")
		b.WriteString(de.Suggestion)
	}
	return &sdk.CallToolResult{
		IsError:           true,
		Content:           []sdk.Content{&sdk.TextContent{Text: b.String()}},
		StructuredContent: p,
	}
}
