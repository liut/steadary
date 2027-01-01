package webapi

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/liut/steadary/pkg/config"
	"github.com/liut/steadary/pkg/identity"
)

// ExecRequest 非交互式命令执行请求
type ExecRequest struct {
	Command   string `json:"command"`
	TimeoutMs int    `json:"timeout_ms"` // 默认 STEADARY_SERVER_SHELL_TIMEOUT
}

// ExecResponse 命令执行结果
type ExecResponse struct {
	Output    string `json:"output"`
	ExitCode  int    `json:"exit_code"`
	Elapsed   string `json:"elapsed"`
	Truncated bool   `json:"truncated,omitempty"`
}

// HandleExec 非交互式单次命令执行
//
//	POST /api/sessions/{uid}/{sid}/exec
//	Body: {"command":"ls -la","timeout_ms":5000}
func (h *handlerImpl) handleExec(w http.ResponseWriter, r *http.Request) {
	sc, err := identity.ParseScarf(r.Context(), r.PathValue, identity.FromHeader(r.Header))
	if err != nil {
		jsonError(w, err.Error(), http.StatusBadRequest)
		return
	}

	var req ExecRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		jsonError(w, "invalid request body", http.StatusBadRequest)
		return
	}
	if req.Command == "" {
		jsonError(w, "command is required", http.StatusBadRequest)
		return
	}
	if req.TimeoutMs <= 0 {
		req.TimeoutMs = int(config.Current.Server.ShellTimeout.Milliseconds())
	}

	sess, err := h.manager.GetOrCreate(sc.OwnerID, sc.SessionID)
	if err != nil {
		jsonError(w, err.Error(), http.StatusInternalServerError)
		return
	}

	start := time.Now()
	timeout := time.Duration(req.TimeoutMs) * time.Millisecond

	exitCode, output, truncated, err := ExecInSession(sess, req.Command, timeout)
	if err != nil {
		jsonError(w, err.Error(), http.StatusInternalServerError)
		return
	}

	jsonOK(w, ExecResponse{
		Output:    output,
		ExitCode:  exitCode,
		Elapsed:   time.Since(start).Round(time.Millisecond).String(),
		Truncated: truncated,
	})
}

// SessionExecuter 标识可执行命令的 session
type SessionExecuter interface {
	io.ReadWriter
	ID() string
}

// ExecInSession 在指定 session 中执行命令并返回输出
// 返回: 命令退出码, output, 是否截断, error（仅执行链路本身失败，非零退出码不算失败）
func ExecInSession(sess SessionExecuter, cmd string, timeout time.Duration) (int, string, bool, error) {
	marker := fmt.Sprintf("__STEADARY_EXEC_END_%s__", sess.ID())
	// 双引号让 $? 展开为命令退出码（单引号会抑制展开）
	fullCmd := cmd + "; echo \"" + marker + " $?\"\n"

	slog.Debug("executing", "cmd", cmd, "timeout", timeout.String())

	if _, err := sess.Write([]byte(fullCmd)); err != nil {
		return -1, "", false, fmt.Errorf("write to session failed: %w", err)
	}

	var buf bytes.Buffer
	readBuf := make([]byte, 4096)
	markerLine := []byte(marker + " ")
	searchFrom := 0
	deadline := time.Now().Add(timeout)
	const maxOutput = 1 << 20 // 1MB

	for {
		if time.Now().After(deadline) {
			slog.Info("timeout", "cmd", cmd, "dur", timeout)
			return -1, "", false, fmt.Errorf("command timeout")
		}
		n, err := sess.Read(readBuf)
		if err != nil {
			slog.Info("read fail", "err", err)
			return -1, "", false, fmt.Errorf("read from session failed: %w", err)
		}
		buf.Write(readBuf[:n])

		// 完成标记必须形如 "marker <数字>" 并独占一行；
		// 退出码不合法（如输出里回显了 marker 字样）则跳过继续找。
		for {
			data := buf.Bytes()
			idx := bytes.Index(data[searchFrom:], markerLine)
			if idx < 0 {
				break
			}
			abs := searchFrom + idx
			line := data[abs+len(markerLine):]
			eol := bytes.IndexAny(line, "\r\n")
			if eol < 0 {
				break // 行不完整，等待更多数据
			}
			exitCode, convErr := strconv.Atoi(strings.TrimSpace(string(line[:eol])))
			if convErr == nil {
				output := stripEcho(bytes.Clone(data[:abs]), fullCmd)
				truncated := len(output) > maxOutput
				if truncated {
					output = output[:maxOutput]
				}
				slog.Debug("executed", "output", string(output), "exit", exitCode, "truncated", truncated)
				return exitCode, string(output), truncated, nil
			}
			searchFrom = abs + len(markerLine) + eol
		}

		if buf.Len() > maxOutput*2 {
			// 防止内存爆炸：截断 buffer，保留尾部（可能包含 marker）
			tail := bytes.Clone(buf.Bytes()[buf.Len()-4096:])
			buf.Reset()
			buf.Write(tail)
			searchFrom = 0
		}
	}
}

// stripEcho 去掉终端回显的输入行（PTY 会将写入内容回显给读端）
func stripEcho(output []byte, cmd string) []byte {
	// 找第一个换行符，越过回显行
	if idx := bytes.IndexByte(output, '\n'); idx >= 0 {
		output = bytes.TrimLeft(output[idx+1:], "\r\n")
	}
	// 去掉末尾的空白字符
	return bytes.TrimRight(output, " \t\r\n")
}
