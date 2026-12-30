DevSite Linux Deployment Package
================================

Contents
--------
  devsite              Static Linux binary (CGO_ENABLED=0, SQLite + Web UIs embedded)
  start.sh             Start service in background (nohup + PID + health check)
  stop.sh              Graceful stop (SIGTERM -> wait 10s -> SIGKILL fallback; supports --force)
  devsite.env.example  Environment configuration template

Quick Start
-----------
1. Extract the archive:
     tar -xzf devsite_<version>_linux_<arch>.tar.gz
     cd devsite-linux-<arch>

2. (Recommended) Copy and edit configuration:
     cp devsite.env.example devsite.env
     vi devsite.env

   Important fields:
     - DEVSITE_LISTEN=0.0.0.0:8080
     - DEVSITE_PUBLIC_URL=https://proto.example.com   (or http://<server-ip>:8080)
     - DEVSITE_ADMIN_PASSWORD=<strong-password>
     - DEVSITE_ALLOW_INSECURE_COOKIE=false            (set true only for plain HTTP)

3. Start service:
     ./start.sh

   If DEVSITE_ADMIN_PASSWORD is unset, start.sh prints the auto-generated password
   from logs/devsite.log on startup.

4. View logs:
     tail -f logs/devsite.log

5. Stop service:
     ./stop.sh
     # or force kill:
     ./stop.sh --force

Data & Security Notes
---------------------
- All runtime data lives under ./data/ (SQLite WAL DB + CAS blobs + .session_secret 0600).
- For production HTTPS, place Caddy or Nginx in front of 127.0.0.1:8080, set
  DEVSITE_ALLOW_INSECURE_COOKIE=false, and keep DEVSITE_ALLOW_FRAME_EMBED=false.
- To enable full subdomain sandbox isolation, configure wildcard DNS pointing to your
  server and set DEVSITE_PREVIEW_DOMAIN=preview.example.com.
