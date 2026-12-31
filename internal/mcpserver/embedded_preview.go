package mcpserver

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/devsite/devsite/internal/domain"
	"github.com/devsite/devsite/internal/pkg/mimeutil"
	"github.com/devsite/devsite/internal/pkg/safepath"
	"github.com/devsite/devsite/internal/publisher"
)

const maxEmbeddedPreviewHTMLBytes = 10 * 1024 * 1024

type versionFilesCacheEntry struct {
	files     []domain.VersionFile
	entryPath string
	expiresAt time.Time
}

// embeddedPreviewServer serves local prototypes and proxies remote historical versions
// over a dedicated 127.0.0.1 ephemeral port so the MCP App iframe can render them safely.
type embeddedPreviewServer struct {
	srv      *Server
	listener net.Listener
	httpSrv  *http.Server
	origin   string

	mu            sync.RWMutex
	protos        map[string]DiscoveredPrototype
	remoteCache   map[string]versionFilesCacheEntry
	remoteCacheMu sync.RWMutex
}

func newEmbeddedPreviewServer(s *Server) (*embeddedPreviewServer, error) {
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	ep := &embeddedPreviewServer{
		srv:         s,
		listener:    ln,
		origin:      "http://" + ln.Addr().String(),
		protos:      map[string]DiscoveredPrototype{},
		remoteCache: map[string]versionFilesCacheEntry{},
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /local-preview/{protoId}", ep.handleLocalRedirect)
	mux.HandleFunc("GET /local-preview/{protoId}/{path...}", ep.handleLocalFile)
	mux.HandleFunc("HEAD /local-preview/{protoId}/{path...}", ep.handleLocalFile)
	mux.HandleFunc("GET /local-events/{protoId}", ep.handleLocalEvents)

	mux.HandleFunc("GET /remote-version/{slug}/{ver}", ep.handleRemoteRedirect)
	mux.HandleFunc("GET /remote-version/{slug}/{ver}/{path...}", ep.handleRemoteFile)

	ep.httpSrv = &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 10 * time.Second,
	}
	go func() {
		_ = ep.httpSrv.Serve(ln)
	}()
	return ep, nil
}

func (ep *embeddedPreviewServer) Origin() string {
	if ep == nil {
		return ""
	}
	return ep.origin
}

func (ep *embeddedPreviewServer) Close() error {
	if ep == nil || ep.httpSrv == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	return ep.httpSrv.Shutdown(ctx)
}

func (ep *embeddedPreviewServer) UpdateRegistry(list []DiscoveredPrototype) {
	ep.mu.Lock()
	defer ep.mu.Unlock()
	m := make(map[string]DiscoveredPrototype, len(list))
	for _, p := range list {
		m[p.ID] = p
	}
	ep.protos = m
}

func (ep *embeddedPreviewServer) lookupProto(id string) (DiscoveredPrototype, bool) {
	ep.mu.RLock()
	p, ok := ep.protos[id]
	ep.mu.RUnlock()
	if ok {
		return p, true
	}
	// Refresh once on cache miss (e.g., direct request after file creation).
	list := ep.srv.discoverPrototypes()
	ep.UpdateRegistry(list)
	ep.mu.RLock()
	p, ok = ep.protos[id]
	ep.mu.RUnlock()
	return p, ok
}

func (ep *embeddedPreviewServer) handleLocalRedirect(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("protoId"))
	http.Redirect(w, r, "/local-preview/"+id+"/", http.StatusFound)
}

func (ep *embeddedPreviewServer) handleLocalFile(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("protoId"))
	proto, ok := ep.lookupProto(id)
	if !ok {
		http.NotFound(w, r)
		return
	}

	relPath := strings.TrimPrefix(r.PathValue("path"), "/")
	if relPath == "" {
		relPath = proto.Entry
	} else if strings.HasSuffix(relPath, "/") {
		relPath += "index.html"
	}

	// Reject raw traversal attempts immediately before resolution.
	cleanRel, err := safepath.CleanRelPath(relPath)
	if err != nil {
		http.Error(w, "invalid path", http.StatusForbidden)
		return
	}
	if safepath.IsHardForbidden(cleanRel) {
		http.Error(w, "forbidden file", http.StatusForbidden)
		return
	}

	absPath, err := safepath.ResolveUnderRoot(proto.RootDir, cleanRel)
	if err != nil {
		http.Error(w, "forbidden path", http.StatusForbidden)
		return
	}

	info, err := os.Stat(absPath)
	if err != nil {
		if os.IsNotExist(err) {
			http.NotFound(w, r)
			return
		}
		http.Error(w, "file read error", http.StatusInternalServerError)
		return
	}
	if info.IsDir() {
		subEntry := path.Join(cleanRel, "index.html")
		if safepath.IsHardForbidden(subEntry) {
			http.Error(w, "forbidden file", http.StatusForbidden)
			return
		}
		subAbs, err := safepath.ResolveUnderRoot(proto.RootDir, subEntry)
		if err != nil {
			http.Error(w, "forbidden path", http.StatusForbidden)
			return
		}
		subInfo, err := os.Stat(subAbs)
		if err != nil || subInfo.IsDir() {
			http.NotFound(w, r)
			return
		}
		cleanRel = subEntry
		absPath = subAbs
		info = subInfo
	}

	ctype := mimeutil.DetectContentType(cleanRel)
	w.Header().Set("Content-Type", ctype)
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	// Intentionally omit X-Frame-Options: DENY so MCP App iframe can embed it.

	if r.Method == http.MethodGet && mimeutil.IsHTML(ctype) && info.Size() <= maxEmbeddedPreviewHTMLBytes {
		raw, err := os.ReadFile(absPath)
		if err != nil {
			http.Error(w, "read failed", http.StatusInternalServerError)
			return
		}
		injected := injectMCPWatchScript(raw, proto.ID, proto.ContentHash)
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
	w.Header().Set("Content-Length", strconv.FormatInt(info.Size(), 10))
	w.WriteHeader(http.StatusOK)
	if r.Method == http.MethodGet {
		_, _ = io.Copy(w, f)
	}
}

func (ep *embeddedPreviewServer) handleLocalEvents(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("protoId"))
	proto, ok := ep.lookupProto(id)
	if !ok {
		http.NotFound(w, r)
		return
	}

	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("Access-Control-Allow-Origin", "*")

	lastHash, _ := ComputePrototypeHash(proto)
	fmt.Fprintf(w, "event: connected\ndata: {\"hash\":%q}\n\n", lastHash)
	flusher.Flush()

	ticker := time.NewTicker(1200 * time.Millisecond)
	defer ticker.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case <-ticker.C:
			curHash, _ := ComputePrototypeHash(proto)
			if curHash != "" && curHash != lastHash {
				lastHash = curHash
				fmt.Fprintf(w, "event: changed\ndata: {\"protoId\":%q,\"hash\":%q}\n\n", id, curHash)
				flusher.Flush()
			}
		}
	}
}

func (ep *embeddedPreviewServer) handleRemoteRedirect(w http.ResponseWriter, r *http.Request) {
	slug := strings.TrimSpace(r.PathValue("slug"))
	ver := strings.TrimSpace(r.PathValue("ver"))
	http.Redirect(w, r, "/remote-version/"+slug+"/"+ver+"/", http.StatusFound)
}

func (ep *embeddedPreviewServer) handleRemoteFile(w http.ResponseWriter, r *http.Request) {
	slug := strings.TrimSpace(r.PathValue("slug"))
	verNum, err := strconv.Atoi(strings.TrimSpace(r.PathValue("ver")))
	if slug == "" || err != nil || verNum < 1 {
		http.Error(w, "invalid version request", http.StatusBadRequest)
		return
	}

	client, _, err := ep.srv.resolveRemoteClient("")
	if err != nil {
		http.Error(w, "not connected to remote server", http.StatusUnauthorized)
		return
	}

	entry, files, err := ep.loadRemoteVersionFiles(r.Context(), client, slug, verNum)
	if err != nil {
		http.Error(w, "failed to load version manifest", http.StatusBadGateway)
		return
	}

	relPath := strings.TrimPrefix(r.PathValue("path"), "/")
	if relPath == "" {
		relPath = entry
		if relPath == "" {
			relPath = "index.html"
		}
	} else if strings.HasSuffix(relPath, "/") {
		relPath += "index.html"
	}
	cleanRel, err := safepath.CleanRelPath(relPath)
	if err != nil {
		http.Error(w, "invalid path", http.StatusForbidden)
		return
	}

	var matched *domain.VersionFile
	for i := range files {
		if strings.EqualFold(files[i].RelPath, cleanRel) {
			matched = &files[i]
			break
		}
	}
	if matched == nil {
		http.NotFound(w, r)
		return
	}

	blobBytes, ctype, err := client.GetBlob(r.Context(), matched.SHA256)
	if err != nil {
		http.Error(w, "failed to fetch blob", http.StatusBadGateway)
		return
	}
	if ctype == "" || ctype == "application/octet-stream" {
		ctype = mimeutil.DetectContentType(cleanRel)
	}
	w.Header().Set("Content-Type", ctype)
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Length", strconv.Itoa(len(blobBytes)))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(blobBytes)
}

func (ep *embeddedPreviewServer) loadRemoteVersionFiles(ctx context.Context, client *publisher.Client, slug string, verNum int) (string, []domain.VersionFile, error) {
	key := fmt.Sprintf("%s:%d", slug, verNum)
	ep.remoteCacheMu.RLock()
	cached, ok := ep.remoteCache[key]
	ep.remoteCacheMu.RUnlock()
	if ok && time.Now().Before(cached.expiresAt) {
		return cached.entryPath, cached.files, nil
	}

	resp, err := client.ListVersionFiles(ctx, slug, verNum)
	if err != nil {
		return "", nil, err
	}
	entryPath := "index.html"
	if resp.EntryPath != "" {
		entryPath = resp.EntryPath
	}
	ep.remoteCacheMu.Lock()
	ep.remoteCache[key] = versionFilesCacheEntry{
		files:     resp.Files,
		entryPath: entryPath,
		expiresAt: time.Now().Add(30 * time.Second),
	}
	ep.remoteCacheMu.Unlock()
	return entryPath, resp.Files, nil
}

func injectMCPWatchScript(htmlBytes []byte, protoID, initialHash string) []byte {
	snippet := []byte(fmt.Sprintf(
		`<script data-devsite-mcp-watch>(function(){try{var id=%q,es=new EventSource("/local-events/"+encodeURIComponent(id));es.addEventListener("changed",function(e){try{window.parent&&window.parent.postMessage({type:"devsite:local-changed",protoId:id},"*");}catch(_){}location.reload();});}catch(_){}})();</script>`,
		protoID,
	))
	_ = initialHash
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
