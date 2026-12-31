---
version: 1
slug: "docs-prototypes-plugin-simplified-html"
primary_target: "docs/prototypes/plugin-simplified.html"
related_targets: []
---

# Surface Brief: docs/prototypes/plugin-simplified.html

- **Scope:** Interactive HTML prototype of the redesigned DevSite AGY plugin panel
- **Mode:** Operate
- **Audience:** Product managers and prototype creators working inside Antigravity IDE
- **Job:** Preview auto-discovered local prototypes inside a wrapped side-pane browser, publish or update them to a collision-free random URL in one click, and manage share links/QR codes, passwords, versions, and pin comments via lightweight popovers without leaving the preview
- **Proof:** Interactive live preview prototypes (checkout, onboarding, billing), working publish/update flow with random URL assignment, inline server connection continuation, historical version preview + rollback, and interactive comment pins
- **Constraints:** Zero file paths, zero manual slugs, zero separate management pages, zero CLI commands, zero external CDN dependencies, zero native alert/confirm dialogs
- **Open decisions:** Final confirmation of side-pane toolbar layout and popover workflows before updating Go/TS production files

## Direction contract

- **THESIS:** Wrap the IDE side-pane browser directly around the live local prototype so seeing the prototype IS selecting it, refusing multi-tab developer dashboards, local path pickers, and manual URL slugs.
- **OWN-WORLD:** Deep kiln-slate (`#162120`) slim 44px browser chrome framing a cool mineral-porcelain viewport stage (`#e7eeec` / `#f2f5f4`), celadon jade (`#0d6e63`) exclusively for primary publish/update actions and synced live seals, warm ochre (`#b45309`) for unsynced local drafts, crimson (`#b42318`) for take-down confirmations, and crisp white floating popovers (`#ffffff`, `#d4dfdd` rules) with tabular numerals.
- **STORY:** A product manager opens the side pane, sees their locally designed prototype rendered immediately, switches between auto-discovered prototypes by title, clicks one button (`发布为站点` or `更新站点`), connects once via DevSite server address + password if not yet connected, and shares the collision-free random link/QR or inspects versions, passwords, and reviewer pin comments via lightweight popovers without ever leaving the preview.
- **FIRST VIEWPORT:** A single 44px deep kiln-slate browser toolbar anchored above a full-bleed live interactive prototype canvas (~92% of panel height), with auto-discovered prototype switcher and viewport toggle on the left, primary `发布为站点` / `更新站点` CTA and compact Share/Versions/Comments/Server popover triggers on the right.
- **FORM:** Celadon Proof Studio (assigned grounded candidate #5), `seed:6f34a96358fae6bf`.
- **FINISH:** "unreviewed and undocumented is unfinished; this build ends with the finish review, the verdict, DESIGN.md, and every shipping raster carrying its provenance"
