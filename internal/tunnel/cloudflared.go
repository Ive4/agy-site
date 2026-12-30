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

const (
	cloudflaredBinary       = "cloudflared"
	defaultStartTimeout     = 30 * time.Second
)

var reTryCloudflareURL = regexp.MustCompile(`https://[a-zA-Z0-9-]+\.trycloudflare\.com`)

// CloudflaredProvider manages a Cloudflare Quick Tunnel (`cloudflared tunnel --url <localURL>`).
type CloudflaredProvider struct {
	runner       Runner
	startTimeout time.Duration

	mu     sync.Mutex
	proc   Process
	status TunnelStatus
}

// CloudflaredOption configures CloudflaredProvider.
type CloudflaredOption func(*CloudflaredProvider)

// WithCloudflaredRunner injects a custom Runner (for tests).
func WithCloudflaredRunner(r Runner) CloudflaredOption {
	return func(p *CloudflaredProvider) {
		if r != nil {
			p.runner = r
		}
	}
}

// WithCloudflaredTimeout overrides the startup URL detection timeout.
func WithCloudflaredTimeout(d time.Duration) CloudflaredOption {
	return func(p *CloudflaredProvider) {
		if d > 0 {
			p.startTimeout = d
		}
	}
}

// NewCloudflaredProvider constructs a Cloudflare Quick Tunnel provider.
func NewCloudflaredProvider(opts ...CloudflaredOption) *CloudflaredProvider {
	p := &CloudflaredProvider{
		runner:       defaultRunner(),
		startTimeout: defaultStartTimeout,
		status:       TunnelStatus{Provider: "cloudflared"},
	}
	for _, opt := range opts {
		if opt != nil {
			opt(p)
		}
	}
	return p
}

var _ TunnelProvider = (*CloudflaredProvider)(nil)

func (p *CloudflaredProvider) Name() string {
	return "cloudflared"
}

func (p *CloudflaredProvider) Available() bool {
	_, err := p.runner.LookPath(cloudflaredBinary)
	return err == nil
}

func (p *CloudflaredProvider) Status() TunnelStatus {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.status
}

func (p *CloudflaredProvider) Start(ctx context.Context, localURL string) (string, error) {
	parsed, err := validateLocalURL(localURL)
	if err != nil {
		return "", err
	}

	binPath, err := p.runner.LookPath(cloudflaredBinary)
	if err != nil {
		msg := "cloudflared binary not found in PATH; install it first (macOS: 'brew install cloudflared', Windows: 'winget install Cloudflare.cloudflared', Linux: https://developers.cloudflare.com/cloudflare-one/connections/connect-networks/downloads/)"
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

	proc, err := p.runner.Start(ctx, binPath, "tunnel", "--url", parsed.String(), "--no-autoupdate")
	if err != nil {
		msg := fmt.Sprintf("failed to start cloudflared tunnel: %v", err)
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
				if match := reTryCloudflareURL.FindString(line); match != "" {
					found = true
					foundCh <- match
				}
			}
		}
		waitErr := proc.Wait()
		if !found {
			detail := strings.TrimSpace(strings.Join(lastLines, " | "))
			if detail != "" {
				errCh <- fmt.Errorf("cloudflared exited before publishing tunnel URL: %s", detail)
			} else if waitErr != nil {
				errCh <- fmt.Errorf("cloudflared exited before publishing tunnel URL: %w", waitErr)
			} else {
				errCh <- fmt.Errorf("cloudflared exited before publishing tunnel URL")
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
			Provider:  "cloudflared",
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
		msg := fmt.Sprintf("timed out after %s waiting for cloudflared trycloudflare.com URL", p.startTimeout)
		p.setError(msg)
		return "", domain.NewError(domain.ErrInternal, msg)

	case <-ctx.Done():
		_ = proc.Kill()
		p.setError(ctx.Err().Error())
		return "", ctx.Err()
	}
}

func (p *CloudflaredProvider) Stop() error {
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

func (p *CloudflaredProvider) setError(msg string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.status.Active = false
	p.status.LastError = msg
}
