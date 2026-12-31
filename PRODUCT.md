# Product

<!-- impeccable:product-schema 1 -->

## Platform

web

## Users

Product managers and prototype creators working inside Antigravity (AGY) IDE who design interactive HTML prototypes locally (often with AI assistance) and need to publish, share, and iterate on them with teammates, stakeholders, or clients — without knowing local file paths, terminal commands, or URL slug conventions.

## Product Purpose

Remove all developer friction between designing a local prototype and sharing a live reviewable link. Users connect once inside the plugin by entering a DevSite server address and admin password, immediately see live previews of all auto-discovered local prototypes on the left, and click a single action to publish as a live site (receiving a collision-free random URL) or update the existing site with a new version.

## Positioning

Preview-first, zero-path prototype publishing wrapped directly around the IDE side-pane browser: seeing the rendered local prototype IS selecting it; there is no separate management dashboard page; publishing automatically assigns a random collision-free URL instead of asking for directory paths or manual slugs; subsequent edits update the same live site in one click.

## Operating Context

Wraps the Antigravity (AGY) side-pane browser into a live local prototype preview container with a slim top toolbar for publishing, updating, sharing, versions, passwords, and reviewer comments — never opening a separate management page and allowing immediate local preview even before connecting a DevSite server. Backed by a self-hosted DevSite Go server (`/api/v1/auth/login`, `/api/v1/tokens`, two-phase CAS upload, projects/versions/shares/comments APIs). Creators alternate between designing prototypes locally, previewing them right in the wrapped side-pane browser, sharing random links or QR codes in team chat, toggling access passwords, rolling back versions, and acting on reviewer pin-point comments via lightweight toolbar popovers.

## Capabilities and Constraints

- **In-plugin connection**: Enter DevSite server URL + admin password once right inside a lightweight toolbar popover (auto-prompted if clicking publish while unconnected, then continuing the publish automatically); the plugin backend authenticates, automatically mints a dedicated API token, and persists it locally (`~/.devsite/credentials.json`, `0600`) so future sessions connect automatically. Includes a collapsible fallback for pasting an existing `dsk_*` API token and in-panel server switching/disconnecting.
- **Auto-discovered local prototypes**: Automatically scans the workspace for all local prototypes and lets users switch between them via friendly titles (derived from HTML `<title>` or folder name) inside the preview toolbar — never asking users to pick a local directory path, never manually editing `.devsite.json`, and allowing local preview immediately before any server is connected.
- **Wrapped side-pane browser publish & update**: The live prototype fills ~92% of the side pane beneath a slim top toolbar carrying direct primary actions — **发布为站点** (for unpublished prototypes, assigning an automatic random URL like `/s/k8m2x9q4`) or **更新站点** (for published prototypes with local changes, publishing a new version to the same URL).
- **Post-publish site management (all via lightweight popovers over the preview, zero extra pages)**:
  1. Copy random access URL and view/save QR code for quick mobile/chat sharing.
  2. Enable, modify, or remove site access password and expiration TTL.
  3. Inspect version history and one-click rollback to any prior version.
  4. View reviewer pin-point comments, mark them resolved/reopened, or send them to the AI assistant to fix.
  5. Take down / delete a published site with safe inline confirmation.
- **Constraints**:
  - Zero terminal CLI commands exposed to end users.
  - Credentials (`dsk_*` tokens, admin passwords) must never enter AI context or `.devsite.json`.
  - Current task deliverable is an interactive HTML prototype (`docs/prototypes/plugin-simplified.html`) for UX and visual review before modifying Go/TS production files.

## Brand Commitments

- Product name: `DevSite`
- Primary UI language: Simplified Chinese (`zh-CN`)
- Existing brand mark: isometric cube emblem (`plugins/devsite/assets/logo.svg`).

## Evidence on Hand

- Existing Go server and APIs (`internal/server/`), MCP Server (`internal/mcpserver/`), and current MCP App (`web/mcp-app/src/main.ts`).
- Prototype content (demo local prototypes, random URLs, versions, and reviewer comments) is synthetic demonstration data for interactive review.

## Product Principles

- **Seeing is selecting**: Never ask a product manager for a file path or slug; show the live rendered prototype so they act directly on what they see.
- **One-click primary rhythm**: Publish once to a collision-free random URL, update in place thereafter; secondary controls stay calm and never compete with the preview-and-publish core.
- **Zero-CLI self-contained setup**: Entering a DevSite server address and password once inside the plugin unlocks the entire workflow permanently.
- **Safe by default**: Random unguessable URLs, optional password gates, automatic sensitive-file filtering, and inline confirmation for destructive actions.

## Accessibility & Inclusion

- Full keyboard operability with visible focus rings, body text contrast >= 4.5:1, semantic controls, and zero reliance on `window.alert` / `window.confirm`.
