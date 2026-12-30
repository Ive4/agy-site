package tunnel

import (
	"context"
	"errors"
	"io"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/devsite/devsite/internal/domain"
)

type mockProcess struct {
	pr     *io.PipeReader
	pw     *io.PipeWriter
	killed atomic.Bool
	done   chan error
}

func newMockProcess() *mockProcess {
	pr, pw := io.Pipe()
	return &mockProcess{
		pr:   pr,
		pw:   pw,
		done: make(chan error, 1),
	}
}

func (p *mockProcess) Output() io.Reader { return p.pr }

func (p *mockProcess) Wait() error {
	err := <-p.done
	_ = p.pr.Close()
	return err
}

func (p *mockProcess) Kill() error {
	p.killed.Store(true)
	_ = p.pw.Close()
	_ = p.pr.Close()
	select {
	case p.done <- errors.New("killed"):
	default:
	}
	return nil
}

func (p *mockProcess) Emit(line string) {
	_, _ = io.WriteString(p.pw, line+"\n")
}

func (p *mockProcess) Exit(err error) {
	_ = p.pw.Close()
	select {
	case p.done <- err:
	default:
	}
}

type mockRunner struct {
	lookPathFn func(file string) (string, error)
	startFn    func(ctx context.Context, name string, args ...string) (Process, error)
}

func (r *mockRunner) LookPath(file string) (string, error) {
	return r.lookPathFn(file)
}

func (r *mockRunner) Start(ctx context.Context, name string, args ...string) (Process, error) {
	return r.startFn(ctx, name, args...)
}

func TestCloudflaredProvider(t *testing.T) {
	ctx := context.Background()

	t.Run("missing binary returns actionable error", func(t *testing.T) {
		p := NewCloudflaredProvider(WithCloudflaredRunner(&mockRunner{
			lookPathFn: func(file string) (string, error) { return "", errors.New("not found") },
		}))
		if p.Name() != "cloudflared" || p.Available() {
			t.Fatalf("unexpected name/available: %s %v", p.Name(), p.Available())
		}
		_, err := p.Start(ctx, "http://127.0.0.1:4173")
		if err == nil || !strings.Contains(err.Error(), "cloudflared") || !strings.Contains(err.Error(), "install") {
			t.Fatalf("expected actionable install error, got %v", err)
		}
	})

	t.Run("parses trycloudflare URL and stops cleanly", func(t *testing.T) {
		proc := newMockProcess()
		var gotArgs []string
		p := NewCloudflaredProvider(
			WithCloudflaredTimeout(2*time.Second),
			WithCloudflaredRunner(&mockRunner{
				lookPathFn: func(file string) (string, error) { return "/usr/local/bin/cloudflared", nil },
				startFn: func(ctx context.Context, name string, args ...string) (Process, error) {
					gotArgs = append([]string{name}, args...)
					go func() {
						proc.Emit("INF Starting Quick Tunnel...")
						proc.Emit("INF +--------------------------------------------------------------------------------------------+")
						proc.Emit("INF |  https://bright-forest-9281.trycloudflare.com                                              |")
						proc.Emit("INF +--------------------------------------------------------------------------------------------+")
					}()
					return proc, nil
				},
			}),
		)

		if !p.Available() {
			t.Fatal("expected Available() == true")
		}
		u, err := p.Start(ctx, "http://127.0.0.1:4173")
		if err != nil {
			t.Fatalf("Start: %v", err)
		}
		if u != "https://bright-forest-9281.trycloudflare.com" {
			t.Fatalf("unexpected public URL: %s", u)
		}
		if len(gotArgs) < 4 || gotArgs[1] != "tunnel" || gotArgs[2] != "--url" || gotArgs[3] != "http://127.0.0.1:4173" {
			t.Fatalf("unexpected cloudflared args: %v", gotArgs)
		}
		st := p.Status()
		if !st.Active || st.PublicURL != u {
			t.Fatalf("unexpected active status: %+v", st)
		}

		if err := p.Stop(); err != nil {
			t.Fatalf("Stop: %v", err)
		}
		if !proc.killed.Load() || p.Status().Active {
			t.Fatalf("expected process killed and status inactive")
		}
	})

	t.Run("exits early without URL", func(t *testing.T) {
		proc := newMockProcess()
		p := NewCloudflaredProvider(WithCloudflaredRunner(&mockRunner{
			lookPathFn: func(file string) (string, error) { return "cloudflared", nil },
			startFn: func(ctx context.Context, name string, args ...string) (Process, error) {
				go func() {
					proc.Emit("ERR connection refused")
					proc.Exit(errors.New("exit status 1"))
				}()
				return proc, nil
			},
		}))
		_, err := p.Start(ctx, "http://127.0.0.1:4173")
		if err == nil || !strings.Contains(err.Error(), "connection refused") {
			t.Fatalf("expected early exit error, got %v", err)
		}
	})

	t.Run("startup timeout kills process", func(t *testing.T) {
		proc := newMockProcess()
		p := NewCloudflaredProvider(
			WithCloudflaredTimeout(80*time.Millisecond),
			WithCloudflaredRunner(&mockRunner{
				lookPathFn: func(file string) (string, error) { return "cloudflared", nil },
				startFn: func(ctx context.Context, name string, args ...string) (Process, error) {
					return proc, nil
				},
			}),
		)
		_, err := p.Start(ctx, "http://127.0.0.1:4173")
		if err == nil || !strings.Contains(err.Error(), "timed out") {
			t.Fatalf("expected timeout error, got %v", err)
		}
		if !proc.killed.Load() {
			t.Fatal("expected timed out process to be killed")
		}
	})
}

func TestTailscaleProvider(t *testing.T) {
	ctx := context.Background()

	t.Run("missing binary returns actionable error", func(t *testing.T) {
		p := NewTailscaleProvider(WithTailscaleRunner(&mockRunner{
			lookPathFn: func(file string) (string, error) { return "", errors.New("not found") },
		}))
		if p.Name() != "tailscale" || p.Available() {
			t.Fatalf("unexpected name/available: %s %v", p.Name(), p.Available())
		}
		_, err := p.Start(ctx, "http://127.0.0.1:4173")
		if err == nil || !strings.Contains(err.Error(), "tailscale") {
			t.Fatalf("expected actionable tailscale error, got %v", err)
		}
	})

	t.Run("parses ts.net funnel URL and stops cleanly", func(t *testing.T) {
		proc := newMockProcess()
		p := NewTailscaleProvider(
			WithTailscaleTimeout(2*time.Second),
			WithTailscaleRunner(&mockRunner{
				lookPathFn: func(file string) (string, error) { return "/usr/bin/tailscale", nil },
				startFn: func(ctx context.Context, name string, args ...string) (Process, error) {
					go func() {
						proc.Emit("Available on the internet:")
						proc.Emit("https://devbox.tail42a1.ts.net/")
						proc.Emit("|-- proxy http://127.0.0.1:4173")
					}()
					return proc, nil
				},
			}),
		)
		u, err := p.Start(ctx, "http://127.0.0.1:4173")
		if err != nil {
			t.Fatalf("Start: %v", err)
		}
		if u != "https://devbox.tail42a1.ts.net" {
			t.Fatalf("unexpected tailscale URL: %s", u)
		}
		if !p.Status().Active {
			t.Fatal("expected active status")
		}
		if err := p.Stop(); err != nil {
			t.Fatalf("Stop: %v", err)
		}
		if !proc.killed.Load() || p.Status().Active {
			t.Fatal("expected stopped status")
		}
	})

	t.Run("rejects invalid localURL", func(t *testing.T) {
		p := NewTailscaleProvider()
		_, err := p.Start(ctx, "")
		if !domain.IsCode(err, domain.ErrInvalidRequest) {
			t.Fatalf("expected ERR_INVALID_REQUEST, got %v", err)
		}
	})
}
