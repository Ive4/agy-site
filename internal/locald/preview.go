package locald

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"strconv"
	"strings"

	"github.com/devsite/devsite/internal/domain"
	"github.com/devsite/devsite/internal/pkg/mimeutil"
	"github.com/devsite/devsite/internal/pkg/safepath"
)

const maxLiveReloadHTMLBytes = 10 * 1024 * 1024 // 10 MiB

// ServePreview serves static prototype files for /preview/{id}/{path...}
// and injects the lightweight SSE live-reload script ONLY in locald HTML responses.
func (d *Daemon) ServePreview(w http.ResponseWriter, r *http.Request, localID string) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		writeLocalError(w, domain.NewError(domain.ErrInvalidRequest, "preview route only supports GET and HEAD"))
		return
	}

	proj, err := d.store.GetLocalProjectByID(r.Context(), localID)
	if err != nil {
		writeLocalError(w, err)
		return
	}

	relPath := strings.TrimPrefix(r.PathValue("path"), "/")
	if relPath == "" {
		relPath = proj.EntryPath
		if relPath == "" {
			relPath = "index.html"
		}
	} else if strings.HasSuffix(relPath, "/") {
		relPath = relPath + "index.html"
	}

	// Clean any redundant "./" while strictly preventing path traversal or symlink escape.
	absPath, err := safepath.ResolveUnderRoot(proj.DirPath, relPath)
	if err != nil {
		writeLocalError(w, err)
		return
	}

	info, err := os.Stat(absPath)
	if err != nil && os.IsNotExist(err) {
		// Fallback for SPA projects whose entry lives in a build subdir (e.g., dist/index.html).
		if entryDir := path.Dir(proj.EntryPath); entryDir != "." && entryDir != "" && !strings.HasPrefix(relPath, entryDir+"/") {
			candRel := path.Join(entryDir, relPath)
			if candAbs, candErr := safepath.ResolveUnderRoot(proj.DirPath, candRel); candErr == nil {
				if candInfo, stErr := os.Stat(candAbs); stErr == nil {
					relPath = candRel
					absPath = candAbs
					info = candInfo
					err = nil
				}
			}
		}
	}
	if err != nil {
		if os.IsNotExist(err) {
			http.NotFound(w, r)
			return
		}
		writeLocalError(w, domain.WrapError(domain.ErrInternal, "failed to stat preview file", err))
		return
	}

	// If a directory was requested without trailing slash, try index.html inside it.
	if info.IsDir() {
		relPath = path.Join(relPath, "index.html")
		absPath, err = safepath.ResolveUnderRoot(proj.DirPath, relPath)
		if err != nil {
			writeLocalError(w, err)
			return
		}
		info, err = os.Stat(absPath)
		if err != nil || info.IsDir() {
			http.NotFound(w, r)
			return
		}
	}

	contentType := mimeutil.DetectContentType(relPath)
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")

	// Inject lightweight SSE live-reload script ONLY for GET HTML responses within size cap.
	if r.Method == http.MethodGet && mimeutil.IsHTML(contentType) && info.Size() <= maxLiveReloadHTMLBytes {
		raw, err := os.ReadFile(absPath)
		if err != nil {
			writeLocalError(w, domain.WrapError(domain.ErrInternal, "failed to read HTML preview file", err))
			return
		}
		injected := InjectLiveReloadScript(raw, localID)
		w.Header().Set("Content-Length", strconv.Itoa(len(injected)))
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(injected)
		return
	}

	f, err := os.Open(absPath)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer f.Close()

	if r.Method == http.MethodHead {
		w.Header().Set("Content-Length", strconv.FormatInt(info.Size(), 10))
		w.WriteHeader(http.StatusOK)
		return
	}

	w.Header().Set("Content-Length", strconv.FormatInt(info.Size(), 10))
	w.WriteHeader(http.StatusOK)
	_, _ = io.Copy(w, f)
}

// InjectLiveReloadScript safely injects the lightweight DevSite locald SSE auto-reload script
// immediately before the last closing </body> tag (case-insensitive), or appends it if none exists.
func InjectLiveReloadScript(htmlBytes []byte, localID string) []byte {
	snippet := []byte(buildLiveReloadSnippet(localID))
	lower := bytes.ToLower(htmlBytes)
	idx := bytes.LastIndex(lower, []byte("</body>"))
	if idx < 0 {
		out := make([]byte, 0, len(htmlBytes)+len(snippet)+1)
		out = append(out, htmlBytes...)
		if len(htmlBytes) > 0 && htmlBytes[len(htmlBytes)-1] != '\n' {
			out = append(out, '\n')
		}
		out = append(out, snippet...)
		return out
	}

	out := make([]byte, 0, len(htmlBytes)+len(snippet))
	out = append(out, htmlBytes[:idx]...)
	out = append(out, snippet...)
	out = append(out, htmlBytes[idx:]...)
	return out
}

func buildLiveReloadSnippet(localID string) string {
	escapedID := url.QueryEscape(localID)
	return fmt.Sprintf(`<script data-devsite-livereload>(function(){var id=%q,es,delay=300,had=false;function connect(){es=new EventSource("/api/v1/local/events?project_id="+id);es.addEventListener("connected",function(){if(had){location.reload();return;}had=true;delay=300;});es.addEventListener("reload",function(e){try{var d=JSON.parse(e.data||"{}");if(d.css_only){var links=document.querySelectorAll('link[rel="stylesheet"]');var ts=Date.now();for(var i=0;i<links.length;i++){var h=links[i].getAttribute("href");if(h){links[i].setAttribute("href",h.replace(/([?&])_devsite_ts=\d+/,"$1").replace(/[?&]$/,"")+(h.indexOf("?")>-1?"&":"?")+"_devsite_ts="+ts);}}return;}}catch(_){}location.reload();});es.onerror=function(){try{es.close();}catch(_){}setTimeout(connect,delay);delay=Math.min(delay*2,5000);};}connect();})();</script>`, escapedID)
}
