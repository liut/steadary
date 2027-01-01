package webapi

import (
	"bytes"
	"io"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/creack/pty"
)

// mockSession 实现 SessionExecuter 接口
type mockSession struct {
	id    string
	input *bytes.Buffer
}

func (m *mockSession) ID() string { return m.id }
func (m *mockSession) Read(b []byte) (int, error) {
	return m.input.Read(b)
}
func (m *mockSession) Write(b []byte) (int, error) {
	return len(b), nil
}

func TestExecInSession(t *testing.T) {
	tests := []struct {
		name      string
		sessionID string
		cmd       string
		readData  string
		timeout   time.Duration
		wantOut   string
		wantExit  int
		wantTrunc bool
		wantErr   bool
	}{
		{
			name:      "simple output",
			sessionID: "sess123",
			cmd:       "echo hello",
			readData:  "echo hello\r\nhello\r\n__STEADARY_EXEC_END_sess123__ 0\r\n",
			timeout:   time.Second,
			wantOut:   "hello",
			wantExit:  0,
			wantTrunc: false,
			wantErr:   false,
		},
		{
			name:      "multiline output",
			sessionID: "sess456",
			cmd:       "ls -la",
			readData:  "ls -la\r\ntotal 8\r\ndrwxr-xr-x 2 user user 4096 Jan 20 10:00 .\r\n__STEADARY_EXEC_END_sess456__ 0\r\n",
			timeout:   time.Second,
			wantOut:   "total 8\r\ndrwxr-xr-x 2 user user 4096 Jan 20 10:00 .",
			wantExit:  0,
			wantTrunc: false,
			wantErr:   false,
		},
		{
			name:      "empty output",
			sessionID: "sess789",
			cmd:       "true",
			readData:  "true\r\n__STEADARY_EXEC_END_sess789__ 0\r\n",
			timeout:   time.Second,
			wantOut:   "",
			wantExit:  0,
			wantTrunc: false,
			wantErr:   false,
		},
		{
			// cat 不存在的文件：stderr 文本作为输出返回，退出码非零但不算执行链路失败。
			name:      "command failure reports stderr and exit code",
			sessionID: "sessfail",
			cmd:       "cat missing.txt",
			readData:  "cat missing.txt\r\ncat: missing.txt: No such file or directory\r\n__STEADARY_EXEC_END_sessfail__ 1\r\n",
			timeout:   time.Second,
			wantOut:   "cat: missing.txt: No such file or directory",
			wantExit:  1,
			wantTrunc: false,
			wantErr:   false,
		},
		{
			name:      "timeout",
			sessionID: "sess timeout",
			cmd:       "sleep 10",
			readData:  "",
			timeout:   10 * time.Millisecond,
			wantErr:   true,
		},
		{
			// 输出中的类似 marker 文本不得被误认为完成标记而提前截断输出。
			name:      "marker-like output is preserved",
			sessionID: "sessmarker",
			cmd:       "cat notes.txt",
			readData:  "cat notes.txt\r\n__STEADARY_EXEC_END_other__ 0\r\nstill output\r\n__STEADARY_EXEC_END_sessmarker__ 0\r\n",
			timeout:   time.Second,
			wantOut:   "__STEADARY_EXEC_END_other__ 0\r\nstill output",
			wantExit:  0,
			wantTrunc: false,
			wantErr:   false,
		},
		{
			// marker 后不是合法退出码时不构成完成标记，输出仍需完整返回。
			name:      "marker with invalid exit token is not a completion",
			sessionID: "sesssuffix",
			cmd:       "echo x",
			readData:  "echo x\r\n__STEADARY_EXEC_END_sesssuffix__EXTRA\r\n__STEADARY_EXEC_END_sesssuffix__ 0\r\n",
			timeout:   time.Second,
			wantOut:   "__STEADARY_EXEC_END_sesssuffix__EXTRA",
			wantExit:  0,
			wantTrunc: false,
			wantErr:   false,
		},
		{
			// marker 后跟非数字 token 时跳过该行，继续找真正的完成标记。
			name:      "invalid exit token is skipped",
			sessionID: "sessbogus",
			cmd:       "echo x",
			readData:  "echo x\r\n__STEADARY_EXEC_END_sessbogus__ not-a-number\r\nreal tail\r\n__STEADARY_EXEC_END_sessbogus__ 3\r\n",
			timeout:   time.Second,
			wantOut:   "__STEADARY_EXEC_END_sessbogus__ not-a-number\r\nreal tail",
			wantExit:  3,
			wantTrunc: false,
			wantErr:   false,
		},
		{
			// 无退出码后缀的旧 marker 不再是有效完成标记。
			name:      "marker without exit code does not complete execution",
			sessionID: "sesseradix",
			cmd:       "echo x",
			readData:  "echo x\r\n__STEADARY_EXEC_END_sesseradix__\r\n",
			timeout:   10 * time.Millisecond,
			wantErr:   true,
		},
		{
			// 旧品牌的 marker 不再是有效的完成标记，锁定更名后完成标记的唯一性。
			name:      "legacy brand marker does not complete execution",
			sessionID: "sesslegacy",
			cmd:       "echo x",
			readData:  "echo x\r\n__STRATA_EXEC_END_sesslegacy__ 0\r\n",
			timeout:   10 * time.Millisecond,
			wantErr:   true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			sess := &mockSession{
				id:    tt.sessionID,
				input: bytes.NewBufferString(tt.readData),
			}

			exitCode, out, truncated, err := ExecInSession(sess, tt.cmd, tt.timeout)

			if (err != nil) != tt.wantErr {
				t.Errorf("ExecInSession() error = %v, wantErr %v", err, tt.wantErr)
				return
			}
			if !tt.wantErr {
				if out != tt.wantOut {
					t.Errorf("ExecInSession() out = %q, want %q", out, tt.wantOut)
				}
				if exitCode != tt.wantExit {
					t.Errorf("ExecInSession() exitCode = %d, want %d", exitCode, tt.wantExit)
				}
				if truncated != tt.wantTrunc {
					t.Errorf("ExecInSession() truncated = %v, want %v", truncated, tt.wantTrunc)
				}
			}
		})
	}
}

func TestStripEcho(t *testing.T) {
	tests := []struct {
		name   string
		output []byte
		cmd    string
		want   string
	}{
		{
			name:   "single line with echo stripped",
			output: []byte("echo hello\r\nhello\r\n"),
			cmd:    "echo hello",
			want:   "hello",
		},
		{
			name:   "multiline keeps subsequent lines",
			output: []byte("echo hello\r\nhello\r\nworld\r\n"),
			cmd:    "echo hello",
			want:   "hello\r\nworld",
		},
		{
			name:   "no newline",
			output: []byte("hello"),
			cmd:    "echo hello",
			want:   "hello",
		},
		{
			name:   "trailing whitespace stripped",
			output: []byte("hello\r\nworld\r\n"),
			cmd:    "echo hello",
			want:   "world",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := stripEcho(tt.output, tt.cmd)
			if string(got) != tt.want {
				t.Errorf("stripEcho() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestExecInSessionWriteError(t *testing.T) {
	sess := &errorWriteSession{}
	_, _, _, err := ExecInSession(sess, "echo hello", time.Second)
	if err == nil {
		t.Error("ExecInSession() expected error for write failure, got nil")
	}
}

type errorWriteSession struct{}

func (e *errorWriteSession) ID() string { return "err" }
func (e *errorWriteSession) Read(b []byte) (int, error) {
	return 0, io.EOF
}
func (e *errorWriteSession) Write(b []byte) (int, error) {
	return 0, io.ErrClosedPipe
}

// ptySession 把 PTY 适配成 SessionExecuter
type ptySession struct {
	io.ReadWriter
	id string
}

func (p *ptySession) ID() string { return p.id }

// TestExecInSessionRealBash 在真实 PTY bash 中验证退出码捕获与 stderr 回传，
// 覆盖 cat 缺失文件场景：错误信息进入输出，退出码原样上报。
func TestExecInSessionRealBash(t *testing.T) {
	cmd := exec.Command("/bin/bash", "-noprofile", "-norc")
	ptmx, err := pty.Start(cmd)
	if err != nil {
		t.Skipf("pty unavailable: %v", err)
	}
	t.Cleanup(func() {
		_ = ptmx.Close()
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
		_ = cmd.Wait()
	})
	sess := &ptySession{ReadWriter: ptmx, id: "ptytest"}

	tests := []struct {
		name     string
		cmd      string
		wantExit int
		wantIn   string
	}{
		{
			name:     "successful command reports exit 0",
			cmd:      "echo pty-hello",
			wantExit: 0,
			wantIn:   "pty-hello",
		},
		{
			name:     "cat missing file reports stderr and exit 1",
			cmd:      "cat /definitely-missing-file-for-pty-test",
			wantExit: 1,
			wantIn:   "No such file or directory",
		},
		{
			name:     "non-zero exit without output",
			cmd:      "false",
			wantExit: 1,
			wantIn:   "",
		},
		{
			// 管道命令的退出码取最后一个进程。
			name:     "pipeline exit code comes from last stage",
			cmd:      "cat /definitely-missing-file-for-pty-test 2>/dev/null | head -1",
			wantExit: 0,
			wantIn:   "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			exitCode, out, _, err := ExecInSession(sess, tt.cmd, 15*time.Second)
			if err != nil {
				t.Fatalf("ExecInSession() error = %v", err)
			}
			if exitCode != tt.wantExit {
				t.Errorf("ExecInSession() exitCode = %d, want %d (out=%q)", exitCode, tt.wantExit, out)
			}
			if tt.wantIn != "" && !strings.Contains(out, tt.wantIn) {
				t.Errorf("ExecInSession() out = %q, want contains %q", out, tt.wantIn)
			}
		})
	}
}
