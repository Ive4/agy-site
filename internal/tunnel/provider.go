package tunnel

import (
	"context"
	"fmt"
	"io"
	"net/url"
	"os/exec"
	"strings"

	"github.com/devsite/devsite/internal/domain"
)

// TunnelStatus describes the runtime state of a temporary public tunnel.
type TunnelStatus struct {
	Provider  string `json:"provider"` // "cloudflared" | "tailscale"
	Active    bool   `json:"active"`
	PublicURL string `json:"public_url,omitempty"`
	LastError string `json:"last_error,omitempty"`
}

// TunnelProvider exposes an optional temporary tunnel adapter for sharing local previews
// when no remote DevSite server is configured.
type TunnelProvider interface {
	Name() string
	Available() bool
	Start(ctx context.Context, localURL string) (publicURL string, err error)
	Stop() error
	Status() TunnelStatus
}

// Process abstracts a running tunnel subprocess for testability without external binaries.
type Process interface {
	Output() io.Reader // Combined stdout/stderr stream
	Wait() error
	Kill() error
}

// Runner abstracts binary lookup and process spawning so unit tests can mock CLI execution.
type Runner interface {
	LookPath(file string) (string, error)
	Start(ctx context.Context, name string, args ...string) (Process, error)
}

type execRunner struct{}

func (execRunner) LookPath(file string) (string, error) {
	return exec.LookPath(file)
}

func (execRunner) Start(ctx context.Context, name string, args ...string) (Process, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	pr, pw := io.Pipe()
	cmd.Stdout = pw
	cmd.Stderr = pw
	if err := cmd.Start(); err != nil {
		_ = pw.Close()
		_ = pr.Close()
		return nil, err
	}
	done := make(chan error, 1)
	go func() {
		err := cmd.Wait()
		_ = pw.Close()
		done <- err
		close(done)
	}()
	return &execProcess{cmd: cmd, pr: pr, done: done}, nil
}

type execProcess struct {
	cmd  *exec.Cmd
	pr   *io.PipeReader
	done chan error
}

func (p *execProcess) Output() io.Reader { return p.pr }

func (p *execProcess) Wait() error {
	err := <-p.done
	_ = p.pr.Close()
	return err
}

func (p *execProcess) Kill() error {
	if p.cmd != nil && p.cmd.Process != nil {
		_ = p.cmd.Process.Kill()
	}
	_ = p.pr.Close()
	return nil
}

func defaultRunner() Runner {
	return execRunner{}
}

func validateLocalURL(raw string) (*url.URL, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, domain.NewError(domain.ErrInvalidRequest, "localURL cannot be empty")
	}
	if !strings.Contains(trimmed, "://") {
		trimmed = "http://" + trimmed
	}
	u, err := url.Parse(trimmed)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, domain.NewError(domain.ErrInvalidRequest, fmt.Sprintf("invalid localURL %q", raw))
	}
	return u, nil
}
