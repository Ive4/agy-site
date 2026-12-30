package mcpserver

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/devsite/devsite/internal/config"
	"github.com/devsite/devsite/internal/domain"
	"github.com/devsite/devsite/internal/locald"
)

// LocalPreviewStatus describes the runtime status of the local preview daemon.
type LocalPreviewStatus struct {
	Running    bool   `json:"running"`
	URL        string `json:"url,omitempty"`
	BaseURL    string `json:"baseUrl,omitempty"`
	PID        int    `json:"pid,omitempty"`
	Dir        string `json:"dir,omitempty"`
	LiveReload bool   `json:"liveReload"`
}

// LocalPreviewController manages starting, inspecting, and stopping `devsite local`.
type LocalPreviewController interface {
	Status(ctx context.Context, dir string) (*LocalPreviewStatus, error)
	Start(ctx context.Context, dir string, port int) (*LocalPreviewStatus, error)
	Stop(ctx context.Context) (*LocalPreviewStatus, error)
}

type defaultLocalPreviewController struct {
	devsiteDir string
	httpClient *http.Client

	mu       sync.Mutex
	childCmd *exec.Cmd
	lastDir  string
	lastURL  string
}

func newDefaultLocalPreviewController(devsiteDir string) *defaultLocalPreviewController {
	return &defaultLocalPreviewController{
		devsiteDir: devsiteDir,
		httpClient: &http.Client{Timeout: 3 * time.Second},
	}
}

func (c *defaultLocalPreviewController) resolveDevSiteDir() string {
	if strings.TrimSpace(c.devsiteDir) != "" {
		return c.devsiteDir
	}
	dir, err := config.DefaultDevSiteDir()
	if err != nil {
		return ""
	}
	return dir
}

func (c *defaultLocalPreviewController) Status(ctx context.Context, dir string) (*LocalPreviewStatus, error) {
	devDir := c.resolveDevSiteDir()
	info, ok := locald.DiscoverRunning(ctx, devDir, c.httpClient)
	if !ok || info == nil {
		return &LocalPreviewStatus{
			Running:    false,
			LiveReload: false,
			Dir:        dir,
		}, nil
	}

	previewURL := info.BaseURL
	resolvedDir := dir
	if dir != "" {
		if absDir, err := filepath.Abs(dir); err == nil {
			resolvedDir = absDir
			if foundURL := c.findProjectPreviewURL(ctx, info.BaseURL, absDir); foundURL != "" {
				previewURL = foundURL
			}
		}
	} else {
		c.mu.Lock()
		if c.lastURL != "" {
			previewURL = c.lastURL
			resolvedDir = c.lastDir
		}
		c.mu.Unlock()
	}

	return &LocalPreviewStatus{
		Running:    true,
		URL:        previewURL,
		BaseURL:    info.BaseURL,
		PID:        info.PID,
		Dir:        resolvedDir,
		LiveReload: true,
	}, nil
}

func (c *defaultLocalPreviewController) Start(ctx context.Context, dir string, port int) (*LocalPreviewStatus, error) {
	devDir := c.resolveDevSiteDir()

	var absDir string
	if strings.TrimSpace(dir) != "" {
		var err error
		absDir, err = filepath.Abs(dir)
		if err != nil {
			return nil, domain.WrapError(domain.ErrInvalidPath, "failed to resolve directory", err)
		}
		info, err := os.Stat(absDir)
		if err != nil || !info.IsDir() {
			return nil, domain.NewError(domain.ErrInvalidPath, fmt.Sprintf("directory does not exist: %s", dir))
		}
	}

	// Reuse existing running locald instance if healthy.
	lockInfo, running := locald.DiscoverRunning(ctx, devDir, c.httpClient)
	if !running {
		exe, err := os.Executable()
		if err != nil {
			return nil, domain.WrapError(domain.ErrInternal, "cannot resolve devsite executable path", err)
		}
		args := []string{"local"}
		if port > 0 {
			args = append(args, "--port", strconv.Itoa(port))
		}
		if devDir != "" {
			args = append(args, "--devsite-dir", devDir)
		}
		if absDir != "" {
			args = append(args, "--register", absDir)
		}

		cmd := exec.Command(exe, args...)
		// Never attach child stdout/stderr to parent's stdio JSON-RPC streams!
		cmd.Stdin = nil
		cmd.Stdout = nil
		cmd.Stderr = nil
		if err := cmd.Start(); err != nil {
			return nil, domain.WrapError(domain.ErrInternal, "failed to start devsite local daemon", err)
		}

		c.mu.Lock()
		c.childCmd = cmd
		c.mu.Unlock()

		// Reap child asynchronously to avoid zombies.
		go func() {
			_ = cmd.Wait()
			c.mu.Lock()
			if c.childCmd == cmd {
				c.childCmd = nil
			}
			c.mu.Unlock()
		}()

		// Wait up to 4 seconds for locald healthz to become ready.
		deadline := time.Now().Add(4 * time.Second)
		for time.Now().Before(deadline) {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			if info, ok := locald.DiscoverRunning(ctx, devDir, c.httpClient); ok {
				lockInfo = info
				running = true
				break
			}
			time.Sleep(100 * time.Millisecond)
		}
		if !running {
			return nil, domain.NewError(domain.ErrInternal, "timed out waiting for devsite local daemon to start")
		}
	}

	previewURL := lockInfo.BaseURL
	if absDir != "" {
		regURL, err := c.registerDir(ctx, lockInfo.BaseURL, absDir)
		if err != nil {
			return nil, err
		}
		if regURL != "" {
			previewURL = regURL
		}
	}

	c.mu.Lock()
	c.lastDir = absDir
	c.lastURL = previewURL
	c.mu.Unlock()

	return &LocalPreviewStatus{
		Running:    true,
		URL:        previewURL,
		BaseURL:    lockInfo.BaseURL,
		PID:        lockInfo.PID,
		Dir:        absDir,
		LiveReload: true,
	}, nil
}

func (c *defaultLocalPreviewController) Stop(ctx context.Context) (*LocalPreviewStatus, error) {
	devDir := c.resolveDevSiteDir()

	c.mu.Lock()
	cmd := c.childCmd
	c.childCmd = nil
	c.lastDir = ""
	c.lastURL = ""
	c.mu.Unlock()

	if cmd != nil && cmd.Process != nil {
		_ = cmd.Process.Kill()
	}

	if info, ok := locald.DiscoverRunning(ctx, devDir, c.httpClient); ok && info != nil && info.PID > 0 && info.PID != os.Getpid() {
		if proc, err := os.FindProcess(info.PID); err == nil && proc != nil {
			_ = proc.Kill()
		}
	}
	_ = config.RemoveLocalLock(devDir)

	return &LocalPreviewStatus{
		Running:    false,
		LiveReload: false,
	}, nil
}

func (c *defaultLocalPreviewController) registerDir(ctx context.Context, baseURL, absDir string) (string, error) {
	payload, _ := json.Marshal(map[string]any{
		"dir_path": absDir,
		"watch":    true,
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(baseURL, "/")+"/api/v1/local/projects", bytes.NewReader(payload))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", baseURL)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return "", domain.WrapError(domain.ErrInternal, "failed to register project with local preview daemon", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 400 {
		return "", domain.NewError(domain.ErrPreflightBlocked, fmt.Sprintf("local preview rejected directory %s (HTTP %d)", absDir, resp.StatusCode))
	}
	var out struct {
		PreviewURL string `json:"preview_url"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return baseURL, nil
	}
	if out.PreviewURL != "" {
		return out.PreviewURL, nil
	}
	return baseURL, nil
}

func (c *defaultLocalPreviewController) findProjectPreviewURL(ctx context.Context, baseURL, absDir string) string {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(baseURL, "/")+"/api/v1/local/projects", nil)
	if err != nil {
		return ""
	}
	resp, err := c.httpClient.Do(req)
	if err != nil || resp.StatusCode != http.StatusOK {
		if resp != nil {
			_ = resp.Body.Close()
		}
		return ""
	}
	defer resp.Body.Close()
	var out struct {
		Items []struct {
			DirPath    string `json:"dir_path"`
			PreviewURL string `json:"preview_url"`
		} `json:"items"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return ""
	}
	cleanTarget := filepath.Clean(absDir)
	for _, it := range out.Items {
		if strings.EqualFold(filepath.Clean(it.DirPath), cleanTarget) {
			return it.PreviewURL
		}
	}
	return ""
}
