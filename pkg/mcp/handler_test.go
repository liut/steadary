package mcp

import (
	"context"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/mark3labs/mcp-go/mcp"
)

func TestSetupToolsInventory(t *testing.T) {
	h := NewHandler(nil, "steadary", "test", 30*time.Second, 45*time.Second)
	tools := h.mcps.ListTools()
	names := make([]string, 0, len(tools))
	for name := range tools {
		names = append(names, name)
	}
	sort.Strings(names)
	if got, want := strings.Join(names, ","), "edit,exec,read,write"; got != want {
		t.Fatalf("tools=%q, want %q", got, want)
	}

	read := tools["read"].Tool
	if read.Annotations.ReadOnlyHint == nil || !*read.Annotations.ReadOnlyHint {
		t.Fatal("read should be marked read-only")
	}
	for _, name := range []string{"write", "edit"} {
		tool := tools[name].Tool
		if tool.Annotations.DestructiveHint == nil || !*tool.Annotations.DestructiveHint {
			t.Fatalf("%s should be marked destructive", name)
		}
	}

	exec := tools["exec"].Tool
	if len(exec.InputSchema.Required) != 1 || exec.InputSchema.Required[0] != "command" {
		t.Fatalf("exec schema changed: %+v", exec.InputSchema)
	}
}

func TestFileToolsRejectMissingIdentity(t *testing.T) {
	h := NewHandler(nil, "steadary", "test", 30*time.Second, 30*time.Second)
	tests := []struct {
		name string
		call func(context.Context, map[string]any) (*mcp.CallToolResult, error)
		args map[string]any
	}{
		{
			name: "read",
			call: h.handleRead,
			args: map[string]any{"path": "file.txt"},
		},
		{
			name: "write",
			call: h.handleWrite,
			args: map[string]any{"path": "file.txt", "content": "text"},
		},
		{
			name: "edit",
			call: h.handleEdit,
			args: map[string]any{
				"path":  "file.txt",
				"edits": []any{map[string]any{"oldText": "old", "newText": "new"}},
			},
		},
		{
			name: "exec",
			call: h.handleExec,
			args: map[string]any{"command": "true"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result, err := tt.call(context.Background(), tt.args)
			if err != nil {
				t.Fatal(err)
			}
			if !result.IsError || !strings.Contains(resultText(result), "owner_id and session_id are required") {
				t.Fatalf("result=%+v text=%q", result, resultText(result))
			}
		})
	}
}

func TestEditValidationReturnsToolErrorBeforeSessionLookup(t *testing.T) {
	h := NewHandler(nil, "steadary", "test", 30*time.Second, 30*time.Second)
	result, err := h.handleEdit(context.Background(), map[string]any{
		"path":  "file.txt",
		"edits": []any{},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !result.IsError || !strings.Contains(resultText(result), "at least one replacement") {
		t.Fatalf("result=%+v text=%q", result, resultText(result))
	}
}

// TestExecToolResultPropagatesCommandFailure 锁定 exec 对 client 的错误反馈契约：
// cat 缺失文件这类非零退出必须以 isError=true 返回，且 stderr 文本与退出码都在正文中。
func TestExecToolResultPropagatesCommandFailure(t *testing.T) {
	tests := []struct {
		name     string
		output   string
		exitCode int
		wantErr  bool
		wantIn   []string
	}{
		{
			name:     "success is plain text",
			output:   "hello",
			exitCode: 0,
			wantErr:  false,
			wantIn:   []string{"hello"},
		},
		{
			name:     "cat missing file surfaces stderr and exit code",
			output:   "cat: nope.txt: No such file or directory",
			exitCode: 1,
			wantErr:  true,
			wantIn:   []string{"cat: nope.txt: No such file or directory", "[exit code 1]"},
		},
		{
			name:     "failure without output still reports exit code",
			output:   "",
			exitCode: 2,
			wantErr:  true,
			wantIn:   []string{"(empty output)", "[exit code 2]"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := execToolResult(tt.exitCode, tt.output)
			if result.IsError != tt.wantErr {
				t.Fatalf("IsError=%v, want %v", result.IsError, tt.wantErr)
			}
			text := resultText(result)
			for _, want := range tt.wantIn {
				if !strings.Contains(text, want) {
					t.Fatalf("text=%q, want contains %q", text, want)
				}
			}
		})
	}
}
