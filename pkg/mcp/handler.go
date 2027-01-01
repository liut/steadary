package mcp

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/liut/steadary/pkg/config"
	"github.com/liut/steadary/pkg/identity"
	"github.com/liut/steadary/pkg/sandbox"
	"github.com/liut/steadary/pkg/webapi"
	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"
)

// Router 注册 MCP 路由
type Router interface {
	Route(mux webapi.Handler)
}

// Handler 处理 MCP 工具调用
type Handler struct {
	manager      *sandbox.Manager
	mcps         *server.MCPServer
	shellTimeout time.Duration
	editTimeout  time.Duration
	fileLocks    *keyedLocker
}

// NewHandler creates a new MCP handler.
func NewHandler(manager *sandbox.Manager, name, version string, shellTimeout, editTimeout time.Duration) *Handler {
	mcpsvr := server.NewMCPServer(name, version)
	h := &Handler{
		manager:      manager,
		mcps:         mcpsvr,
		shellTimeout: shellTimeout,
		editTimeout:  editTimeout,
		fileLocks:    newKeyedLocker(),
	}
	SetupTools(mcpsvr, h)
	return h
}

var _ Router = (*Handler)(nil)

// Route 注册 MCP 路由
func (h *Handler) Route(mux webapi.Handler) {
	opts := []server.StreamableHTTPOption{
		server.WithHTTPContextFunc(builtContextFromRequest),
	}
	if hosts := config.Current.Server.AllowedHosts; len(hosts) > 0 {
		opts = append(opts, server.WithAllowedHosts(hosts...))
	}
	mux.Handle("/mcp/", server.NewStreamableHTTPServer(h.mcps, opts...))
}

func builtContextFromRequest(ctx context.Context, r *http.Request) context.Context {
	return identity.ContextWithScarf(ctx, identity.Scarf{
		OwnerID:   r.Header.Get(identity.HeaderOwnerID),
		SessionID: r.Header.Get(identity.HeaderSessionID),
	})
}

func (h *Handler) sessionForCall(ctx context.Context, args map[string]any) (*sandbox.Session, error) {
	sc, err := identity.ParseScarf(ctx, identity.FromArgs(args))
	if err != nil {
		return nil, err
	}
	sess, err := h.manager.GetOrCreate(sc.OwnerID, sc.SessionID)
	if err != nil {
		return nil, fmt.Errorf("session failed: %w", err)
	}
	return sess, nil
}

func (h *Handler) handleExec(ctx context.Context, args map[string]any) (*mcp.CallToolResult, error) {
	sc, err := identity.ParseScarf(ctx, identity.FromArgs(args))
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	command, _ := args["command"].(string)
	timeoutMs, _ := args["timeout_ms"].(float64)

	if command == "" {
		return mcp.NewToolResultError("command is required"), nil
	}

	timeout := int(h.shellTimeout.Milliseconds())
	if timeoutMs > 0 {
		timeout = int(timeoutMs)
	}

	sess, err := h.manager.GetOrCreate(sc.OwnerID, sc.SessionID)
	if err != nil {
		return mcp.NewToolResultError("session failed: " + err.Error()), nil
	}

	exitCode, output, _, err := webapi.ExecInSession(sess, command, time.Duration(timeout)*time.Millisecond)
	if err != nil {
		slog.Info("exec fail", "cmd", command, "err", err)
		return mcp.NewToolResultError("exec failed: " + err.Error()), nil
	}

	return execToolResult(exitCode, output), nil
}

// execToolResult 将命令输出与退出码组装为 MCP 工具结果：
// 非零退出码以 isError=true 返回，输出（含 stderr）与 "[exit code N]" 一并反馈给 client。
func execToolResult(exitCode int, output string) *mcp.CallToolResult {
	if output == "" {
		output = "(empty output)"
	}
	result := mcp.NewToolResultText(output)
	if exitCode != 0 {
		result.Content[0] = mcp.NewTextContent(fmt.Sprintf("%s\n\n[exit code %d]", output, exitCode))
		result.IsError = true
	}
	return result
}
