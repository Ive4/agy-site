package mcpserver

func buildToolDefinitions() []ToolDefinition {
	appOnlyMeta := map[string]any{
		"ui": map[string]any{
			"visibility": []string{"app"},
		},
	}

	panelMeta := map[string]any{
		"ui": map[string]any{
			"resourceUri": PanelResourceURI,
		},
		"com.google.antigravity/ui": map[string]any{
			"entrypoints": []map[string]any{
				{"type": "aux_pane", "title": "DevSite", "hideFloatingComposer": true},
				{"type": "global", "title": "DevSite"},
			},
		},
	}

	return []ToolDefinition{
		// --- Eager (4) ---
		{
			Name:        "devsite_publish",
			Description: "Scan a local prototype directory, block sensitive files, and incrementally publish to DevSite via content-addressed storage (CAS). Respects .devsite.json and returns shareable preview/version URLs.",
			Annotations: &ToolAnnotations{
				Title:           "Publish Prototype to DevSite",
				ReadOnlyHint:    boolPtr(false),
				DestructiveHint: boolPtr(false),
				IdempotentHint:  boolPtr(true),
				OpenWorldHint:   boolPtr(true),
			},
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"dir": map[string]any{
						"type":        "string",
						"description": "Absolute or relative path to the prototype directory; defaults to the current workspace root.",
					},
					"projectSlug": map[string]any{
						"type":        "string",
						"pattern":     "^[a-z0-9][a-z0-9-]{1,62}[a-z0-9]$",
						"description": "Project slug; defaults to .devsite.json projectSlug or directory name.",
					},
					"entry": map[string]any{
						"type":        "string",
						"default":     "index.html",
						"description": "Relative path to the entry HTML file.",
					},
					"note": map[string]any{
						"type":        "string",
						"maxLength":   500,
						"description": "Changelog / version note for this release.",
					},
					"access": map[string]any{
						"type":        "string",
						"enum":        []string{"public", "password", "token"},
						"description": "Access control policy; defaults to .devsite.json defaultAccess.",
					},
					"password": map[string]any{
						"type":        "string",
						"minLength":   4,
						"maxLength":   64,
						"description": "Optional password when access is 'password'.",
					},
					"ttl": map[string]any{
						"type":        "string",
						"description": "Expiration TTL such as '24h', '7d', '30d', or 'never'.",
					},
					"runBuild": map[string]any{
						"type":        "boolean",
						"default":     false,
						"description": "Whether to execute buildCmd from .devsite.json before scanning.",
					},
					"dryRun": map[string]any{
						"type":        "boolean",
						"default":     false,
						"description": "Scan, validate security rules, and estimate CAS delta without uploading.",
					},
				},
				"additionalProperties": false,
			},
		},
		{
			Name:        "devsite_list",
			Description: "List remote DevSite prototype projects with optional keyword, folder, tag, and demand status filtering plus pagination.",
			Annotations: &ToolAnnotations{
				Title:           "List DevSite Projects",
				ReadOnlyHint:    boolPtr(true),
				DestructiveHint: boolPtr(false),
				IdempotentHint:  boolPtr(true),
				OpenWorldHint:   boolPtr(true),
			},
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"query": map[string]any{
						"type":        "string",
						"description": "Filter projects by slug or title.",
					},
					"folder": map[string]any{
						"type":        "string",
						"description": "Filter projects by folder.",
					},
					"tag": map[string]any{
						"type":        "string",
						"description": "Filter projects by tag.",
					},
					"status": map[string]any{
						"type":        "string",
						"enum":        []string{"draft", "review", "approved", "archived"},
						"description": "Filter projects by demand status.",
					},
					"limit": map[string]any{
						"type":    "integer",
						"minimum": 1,
						"maximum": 50,
						"default": 20,
					},
					"cursor": map[string]any{
						"type":        "string",
						"description": "Pagination cursor.",
					},
				},
				"additionalProperties": false,
			},
		},
		{
			Name:        "devsite_get_info",
			Description: "Get details, version history, and active share links for a single DevSite project.",
			Annotations: &ToolAnnotations{
				Title:           "Get DevSite Project Info",
				ReadOnlyHint:    boolPtr(true),
				DestructiveHint: boolPtr(false),
				IdempotentHint:  boolPtr(true),
				OpenWorldHint:   boolPtr(true),
			},
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"projectSlug": map[string]any{
						"type":        "string",
						"description": "Project slug; inferred from workspace .devsite.json if omitted.",
					},
					"versionLimit": map[string]any{
						"type":    "integer",
						"minimum": 1,
						"maximum": 30,
						"default": 10,
					},
				},
				"additionalProperties": false,
			},
		},
		{
			Name:        "devsite_open_panel",
			Description: "Open or focus the interactive DevSite dashboard panel (aux_pane / global). All arguments are optional.",
			Annotations: &ToolAnnotations{
				Title:           "Open DevSite Panel",
				ReadOnlyHint:    boolPtr(true),
				DestructiveHint: boolPtr(false),
				IdempotentHint:  boolPtr(true),
				OpenWorldHint:   boolPtr(false),
			},
			Meta: panelMeta,
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"projectSlug": map[string]any{
						"type":        "string",
						"description": "Optional project slug to focus.",
					},
					"dir": map[string]any{
						"type":        "string",
						"description": "Optional local prototype directory or HTML file path to focus.",
					},
					"tab": map[string]any{
						"type":        "string",
						"enum":        []string{"overview", "versions", "access", "comments"},
						"default":     "overview",
						"description": "Initial dashboard tab.",
					},
				},
				"additionalProperties": false,
			},
		},

		// --- Lazy (5) ---
		{
			Name:        "devsite_update_access",
			Description: "Update project access policy (public/password/token), password, TTL, or create/revoke independent share links.",
			Annotations: &ToolAnnotations{
				Title:           "Update Project Access & Share Links",
				ReadOnlyHint:    boolPtr(false),
				DestructiveHint: boolPtr(false),
				IdempotentHint:  boolPtr(true),
				OpenWorldHint:   boolPtr(true),
			},
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"projectSlug"},
				"properties": map[string]any{
					"projectSlug": map[string]any{"type": "string"},
					"access": map[string]any{
						"type": "string",
						"enum": []string{"public", "password", "token"},
					},
					"password": map[string]any{
						"type":      "string",
						"minLength": 4,
						"maxLength": 64,
					},
					"ttl": map[string]any{
						"type":        "string",
						"description": "Expiration TTL such as '24h', '7d', 'never'.",
					},
					"createShareLink": map[string]any{
						"type":    "boolean",
						"default": false,
					},
					"revokeShareLinkId": map[string]any{
						"type": "string",
					},
				},
				"additionalProperties": false,
			},
		},
		{
			Name:        "devsite_rollback",
			Description: "Roll back a project's active preview version to a specified historical version number.",
			Annotations: &ToolAnnotations{
				Title:           "Rollback Project Version",
				ReadOnlyHint:    boolPtr(false),
				DestructiveHint: boolPtr(false),
				IdempotentHint:  boolPtr(true),
				OpenWorldHint:   boolPtr(true),
			},
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"projectSlug", "targetVersion"},
				"properties": map[string]any{
					"projectSlug": map[string]any{"type": "string"},
					"targetVersion": map[string]any{
						"type":    "integer",
						"minimum": 1,
					},
					"reason": map[string]any{
						"type":      "string",
						"maxLength": 300,
					},
				},
				"additionalProperties": false,
			},
		},
		{
			Name:        "devsite_delete",
			Description: "Delete a historical version or an entire project. Requires confirmSlug matching projectSlug; protects active version.",
			Annotations: &ToolAnnotations{
				Title:           "Delete DevSite Project or Version",
				ReadOnlyHint:    boolPtr(false),
				DestructiveHint: boolPtr(true),
				IdempotentHint:  boolPtr(false),
				OpenWorldHint:   boolPtr(true),
			},
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"projectSlug", "confirmSlug"},
				"properties": map[string]any{
					"projectSlug": map[string]any{"type": "string"},
					"version": map[string]any{
						"type":        "integer",
						"minimum":     1,
						"description": "Delete only this version number; omit to delete the entire project.",
					},
					"confirmSlug": map[string]any{
						"type":        "string",
						"description": "Must match projectSlug to confirm deletion.",
					},
				},
				"additionalProperties": false,
			},
		},
		{
			Name:        "devsite_local_preview",
			Description: "Start, inspect status, or stop the local hot-reload preview daemon (devsite local).",
			Annotations: &ToolAnnotations{
				Title:           "Control Local Preview Daemon",
				ReadOnlyHint:    boolPtr(false),
				DestructiveHint: boolPtr(false),
				IdempotentHint:  boolPtr(true),
				OpenWorldHint:   boolPtr(false),
			},
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"action"},
				"properties": map[string]any{
					"action": map[string]any{
						"type": "string",
						"enum": []string{"start", "stop", "status"},
					},
					"dir": map[string]any{
						"type":        "string",
						"description": "Prototype directory when action is 'start'.",
					},
					"port": map[string]any{
						"type":    "integer",
						"minimum": 1024,
						"maximum": 65535,
					},
				},
				"additionalProperties": false,
			},
		},
		{
			Name:        "devsite_list_comments",
			Description: "List spec annotations and reviewer pin-point comments (with coordinates, pin numbers, category, threads, and inherited spec pins) for a project.",
			Annotations: &ToolAnnotations{
				Title:           "List Prototype Comments",
				ReadOnlyHint:    boolPtr(true),
				DestructiveHint: boolPtr(false),
				IdempotentHint:  boolPtr(true),
				OpenWorldHint:   boolPtr(true),
			},
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"projectSlug"},
				"properties": map[string]any{
					"projectSlug": map[string]any{"type": "string"},
					"version": map[string]any{
						"type":        "integer",
						"minimum":     1,
						"description": "Version number filter; defaults to active version when omitted.",
					},
					"versionNum": map[string]any{
						"type":        "integer",
						"minimum":     1,
						"description": "Alias for version.",
					},
					"pagePath": map[string]any{
						"type":        "string",
						"description": "Optional page path filter.",
					},
					"kind": map[string]any{
						"type":        "string",
						"enum":        []string{"spec", "review", "all"},
						"default":     "all",
						"description": "Filter by annotation track: spec, review, or all.",
					},
					"category": map[string]any{
						"type":        "string",
						"description": "Optional category filter (e.g. business_rule, interaction, api, edge_case, design, question).",
					},
					"includeInherited": map[string]any{
						"type":        "boolean",
						"default":     true,
						"description": "Include persistent spec annotations inherited from earlier versions.",
					},
					"status": map[string]any{
						"type":    "string",
						"enum":    []string{"open", "resolved", "all"},
						"default": "open",
					},
					"limit": map[string]any{
						"type":    "integer",
						"minimum": 1,
						"maximum": 100,
						"default": 30,
					},
				},
				"additionalProperties": false,
			},
		},

		// --- Spec Intelligence & Handoff (5) ---
		{
			Name:        "devsite_get_spec",
			Description: "Fetch the complete AI Requirement Brief for a DevSite prototype (accepts projectSlug or any pasted DevSite URL). Includes demand status, folder, page tree, project/page PRDs, persistent spec pins, and open review threads.",
			Annotations: &ToolAnnotations{
				Title:           "Get Prototype Spec Brief",
				ReadOnlyHint:    boolPtr(true),
				DestructiveHint: boolPtr(false),
				IdempotentHint:  boolPtr(true),
				OpenWorldHint:   boolPtr(true),
			},
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"projectSlug": map[string]any{
						"type":        "string",
						"description": "Project slug (or pasted DevSite URL). Inferred from .devsite.json if omitted.",
					},
					"url": map[string]any{
						"type":        "string",
						"description": "Optional DevSite share/preview URL (e.g. https://host/s/abc123/v/2/).",
					},
					"version": map[string]any{
						"type":        "integer",
						"minimum":     1,
						"description": "Optional version number; defaults to active version or version in URL.",
					},
					"format": map[string]any{
						"type":    "string",
						"enum":    []string{"summary", "markdown"},
						"default": "summary",
					},
				},
				"additionalProperties": false,
			},
		},
		{
			Name:        "devsite_read_page",
			Description: "Inspect a single prototype page's structured HTML/CSS outline (headings, forms, buttons, links, design tokens, text summary) and bounded source code.",
			Annotations: &ToolAnnotations{
				Title:           "Read Prototype Page Outline",
				ReadOnlyHint:    boolPtr(true),
				DestructiveHint: boolPtr(false),
				IdempotentHint:  boolPtr(true),
				OpenWorldHint:   boolPtr(true),
			},
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"pagePath"},
				"properties": map[string]any{
					"projectSlug": map[string]any{
						"type":        "string",
						"description": "Project slug (or pasted DevSite URL).",
					},
					"url": map[string]any{
						"type":        "string",
						"description": "Optional DevSite URL.",
					},
					"pagePath": map[string]any{
						"type":        "string",
						"description": "Relative POSIX path of the HTML page (e.g. index.html or pages/checkout.html).",
					},
					"version": map[string]any{
						"type":    "integer",
						"minimum": 1,
					},
					"includeSource": map[string]any{
						"type":    "boolean",
						"default": true,
					},
				},
				"additionalProperties": false,
			},
		},
		{
			Name:        "devsite_diff_versions",
			Description: "Compare two versions of a DevSite prototype: returns changed pages, bounded unified text diffs, and spec/review annotation changes.",
			Annotations: &ToolAnnotations{
				Title:           "Diff Prototype Versions",
				ReadOnlyHint:    boolPtr(true),
				DestructiveHint: boolPtr(false),
				IdempotentHint:  boolPtr(true),
				OpenWorldHint:   boolPtr(true),
			},
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"projectSlug": map[string]any{
						"type":        "string",
						"description": "Project slug (or pasted DevSite URL).",
					},
					"url": map[string]any{
						"type":        "string",
						"description": "Optional DevSite URL.",
					},
					"fromVersion": map[string]any{
						"type":    "integer",
						"minimum": 1,
					},
					"toVersion": map[string]any{
						"type":    "integer",
						"minimum": 1,
					},
				},
				"additionalProperties": false,
			},
		},
		{
			Name:        "devsite_pull",
			Description: "Download a DevSite prototype version's files and compiled SPECS.md into a local reference directory (defaults to <workspace>/.devsite-ref/<slug>) with strict path-traversal protection.",
			Annotations: &ToolAnnotations{
				Title:           "Pull Prototype & Specs Locally",
				ReadOnlyHint:    boolPtr(false),
				DestructiveHint: boolPtr(false),
				IdempotentHint:  boolPtr(true),
				OpenWorldHint:   boolPtr(true),
			},
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"projectSlug": map[string]any{
						"type":        "string",
						"description": "Project slug (or pasted DevSite URL).",
					},
					"url": map[string]any{
						"type":        "string",
						"description": "Optional DevSite URL.",
					},
					"version": map[string]any{
						"type":    "integer",
						"minimum": 1,
					},
					"outDir": map[string]any{
						"type":        "string",
						"description": "Local destination directory; defaults to <workspace>/.devsite-ref/<slug>.",
					},
				},
				"additionalProperties": false,
			},
		},
		{
			Name:        "devsite_annotate",
			Description: "Bidirectional annotation & spec tool: create/reply/update spec annotations or review comments, upsert per-page PRD markdown, or update project demand status.",
			Annotations: &ToolAnnotations{
				Title:           "Annotate Prototype or Update Spec",
				ReadOnlyHint:    boolPtr(false),
				DestructiveHint: boolPtr(false),
				IdempotentHint:  boolPtr(false),
				OpenWorldHint:   boolPtr(true),
			},
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"action"},
				"properties": map[string]any{
					"projectSlug": map[string]any{"type": "string"},
					"url":         map[string]any{"type": "string"},
					"action": map[string]any{
						"type": "string",
						"enum": []string{"create", "reply", "update", "upsert_page_spec", "set_status"},
					},
					"version":      map[string]any{"type": "integer", "minimum": 1},
					"pagePath":     map[string]any{"type": "string"},
					"title":        map[string]any{"type": "string"},
					"kind":         map[string]any{"type": "string", "enum": []string{"spec", "review"}},
					"category":     map[string]any{"type": "string", "enum": []string{"general", "business_rule", "interaction", "api", "edge_case", "design", "question"}},
					"anchorLabel":  map[string]any{"type": "string"},
					"anchorX":      map[string]any{"type": "number", "minimum": 0, "maximum": 1},
					"anchorY":      map[string]any{"type": "number", "minimum": 0, "maximum": 1},
					"anchorW":      map[string]any{"type": "number", "minimum": 0, "maximum": 1},
					"anchorH":      map[string]any{"type": "number", "minimum": 0, "maximum": 1},
					"body":         map[string]any{"type": "string"},
					"parentId":     map[string]any{"type": "string"},
					"commentId":    map[string]any{"type": "string"},
					"resolved":     map[string]any{"type": "boolean"},
					"persistent":   map[string]any{"type": "boolean"},
					"authorName":   map[string]any{"type": "string"},
					"authorRole":   map[string]any{"type": "string", "enum": []string{"pm", "dev", "reviewer", "ai"}},
					"demandStatus": map[string]any{"type": "string", "enum": []string{"draft", "review", "approved", "archived"}},
					"specMarkdown": map[string]any{"type": "string"},
				},
				"additionalProperties": false,
			},
		},

		// --- App-only (2) ---
		{
			Name:        "devsite_app_state",
			Description: "App-only state loader for the DevSite MCP App dashboard.",
			Annotations: &ToolAnnotations{
				Title:           "DevSite App State",
				ReadOnlyHint:    boolPtr(true),
				DestructiveHint: boolPtr(false),
				IdempotentHint:  boolPtr(true),
				OpenWorldHint:   boolPtr(true),
			},
			Meta: appOnlyMeta,
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"section": map[string]any{
						"type":    "string",
						"enum":    []string{"bootstrap", "projects", "project_detail", "prototype_detail", "comments", "local_workspace", "remote_projects", "remote_detail", "remote_diff"},
						"default": "bootstrap",
					},
					"projectSlug": map[string]any{"type": "string"},
					"protoId":     map[string]any{"type": "string"},
					"cursor":      map[string]any{"type": "string"},
					"query":       map[string]any{"type": "string"},
					"folder":      map[string]any{"type": "string"},
					"status":      map[string]any{"type": "string"},
					"version":     map[string]any{"type": "integer", "minimum": 1},
					"fromVersion": map[string]any{"type": "integer", "minimum": 1},
					"toVersion":   map[string]any{"type": "integer", "minimum": 1},
				},
				"additionalProperties": false,
			},
		},
		{
			Name:        "devsite_app_action",
			Description: "App-only mutation and preference persistence handler for the DevSite MCP App dashboard.",
			Annotations: &ToolAnnotations{
				Title:           "DevSite App Action",
				ReadOnlyHint:    boolPtr(false),
				DestructiveHint: boolPtr(false),
				IdempotentHint:  boolPtr(false),
				OpenWorldHint:   boolPtr(true),
			},
			Meta: appOnlyMeta,
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"action"},
				"properties": map[string]any{
					"action": map[string]any{
						"type": "string",
						"enum": []string{
							"save_ui_prefs",
							"publish_workspace",
							"update_access",
							"create_share_link",
							"revoke_share_link",
							"rollback_version",
							"resolve_comment",
							"toggle_local_preview",
							"delete_version",
							"delete_project",
							"probe_server",
							"connect_server",
							"disconnect_server",
							"publish_prototype",
							"unpublish_prototype",
							"select_prototype",
							"refresh_prototypes",
							"select_remote_project",
							"create_annotation",
							"reply_comment",
							"update_demand_status",
							"upsert_page_spec",
							"pull_project",
							"diff_versions",
						},
					},
					"payload": map[string]any{
						"type":        "object",
						"description": "Action-specific structured payload.",
					},
				},
				"additionalProperties": false,
			},
		},
	}
}
