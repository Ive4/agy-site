package tunnel

import (
	"bufio"
	"context"
	"fmt"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/devsite/devsite/internal/domain"
)

const tailscaleBinary = "tailscale"

var reTailscaleURL = regexp.MustCompile(`https://[a-zA-Z0-9.-]+\.ts\.net(?::[0-9]+)?(?:/[^\s]*)?`)

// TailscaleProvider manages a Tailscale Funnel tunnel (`tailscale funnel <target>`).
type TailscaleProvider struct {
	runner       Runner
	startTimeout time.Duration

	mu     sync.Mutex
	proc   Process
	status TunnelStatus
}

// TailscaleOption configures TailscaleProvider.
type TailscaleOption func(*TailscaleProvider)

// WithTailscaleRunner injects a custom Runner (for tests).
func WithTailscaleRunner(r Runner) TailscaleOption {
	return func(p *TailscaleProvider) {
		if r != nil {
			p.runner = r
		}
	}
}

// WithTailscaleTimeout overrides the startup URL detection timeout.
func WithTailscaleTimeout(d time.Duration) TailscaleOption {
	return func(p *TailscaleProvider) {
		if d > 0 {
			p.startTimeout = d
		}
	}
}

// NewTailscaleProvider constructs a Tailscale Funnel provider.
func NewTailscaleProvider(opts ...TailscaleOption) *TailscaleProvider {
	p := &TailscaleProvider{
		runner:       defaultRunner(),
		startTimeout: defaultStartTimeout,
		status:       TunnelStatus{Provider: "tailscale"},
	}
	for _, opt := range opts {
		if opt != nil {
			opt(p)
		}
	}
	return p
}

var _ TunnelProvider = (*TailscaleProvider)(nil)

func (p *TailscaleProvider) Name() string {
	return "tailscale"
}

func (p *TailscaleProvider) Available() bool {
	_, err := p.runner.LookPath(tailscaleBinary)
	return err == nil
}

func (p *TailscaleProvider) Status() TunnelStatus {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.status
}

func (p *TailscaleProvider) Start(ctx context.Context, localURL string) (string, error) {
	parsed, err := validateLocalURL(localURL)
	if err != nil {
		return "", err
	}

	binPath, err := p.runner.LookPath(tailscaleBinary)
	if err != nil {
		msg := "tailscale binary not found in PATH; install Tailscale (https://tailscale.com/download) and enable Funnel in your tailnet ACL policy"
		p.setError(msg)
		return "", domain.WrapError(domain.ErrPreflightBlocked, msg, err)
	}

	p.mu.Lock()
	if p.proc != nil && p.status.Active {
		u := p.status.PublicURL
		p.mu.Unlock()
		return u, nil
	}
	p.mu.Unlock()

	target := parsed.String()
	proc, err := p.runner.Start(ctx, binPath, "funnel", target)
	if err != nil {
		msg := fmt.Sprintf("failed to start tailscale funnel: %v", err)
		p.setError(msg)
		return "", domain.WrapError(domain.ErrInternal, msg, err)
	}

	foundCh := make(chan string, 1)
	errCh := make(chan error, 1)

	go func() {
		scanner := bufio.NewScanner(proc.Output())
		var lastLines []string
		found := false
		for scanner.Scan() {
			line := scanner.Text()
			if len(lastLines) < 10 {
				lastLines = append(lastLines, line)
			} else {
				lastLines = append(lastLines[1:], line)
			}
			if !found {
				if match := reTailscaleURL.FindString(line); match != "" {
					found = true
					foundCh <- strings.TrimRight(match, "/")
				}
			}
		}
		waitErr := proc.Wait()
		if !found {
			detail := strings.TrimSpace(strings.Join(lastLines, " | "))
			if detail != "" {
				errCh <- fmt.Errorf("tailscale funnel exited before reporting a public .ts.net URL: %s", detail)
			} else if waitErr != nil {
				errCh <- fmt.Errorf("tailscale funnel exited before reporting a public .ts.net URL: %w", waitErr)
			} else {
				errCh <- fmt.Errorf("tailscale funnel exited before reporting a public .ts.net URL")
			}
		}
		p.mu.Lock()
		if p.proc == proc {
			p.status.Active = false
			p.proc = nil
		}
		p.mu.Unlock()
	}()

	startTimer := time.NewTimer(p.startTimeout)
	defer startTimer.Stop()

	select {
	case publicURL := <-foundCh:
		p.mu.Lock()
		p.proc = proc
		p.status = TunnelStatus{
			Provider:  "tailscale",
			Active:    true,
			PublicURL: publicURL,
		}
		p.mu.Unlock()
		return publicURL, nil

	case startErr := <-errCh:
		_ = proc.Kill()
		p.setError(startErr.Error())
		return "", domain.WrapError(domain.ErrInternal, startErr.Error(), startErr)

	case <-startTimer.C:
		_ = proc.Kill()
		msg := fmt.Sprintf("timed out after %s waiting for tailscale funnel URL", p.startTimeout)
		p.setError(msg)
		return "", domain.NewError(domain.ErrInternal, msg)

	case <-ctx.Done():
		_ = proc.Kill()
		p.setError(ctx.Err().Error())
		return "", ctx.Err()
	}
}

func (p *TailscaleProvider) Stop() error {
	p.mu.Lock()
	proc := p.proc
	p.proc = nil
	p.status.Active = false
	p.status.PublicURL = ""
	p.mu.Unlock()

	if proc != nil {
		return proc.Kill()
	}
	return nil
}

func (p *TailscaleProvider) setError(msg string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.status.Active = false
	p.status.LastError = msg
}
