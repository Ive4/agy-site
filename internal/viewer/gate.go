package viewer

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/devsite/devsite/internal/auth"
	"github.com/devsite/devsite/internal/domain"
)

// GateOutcome captures the evaluated access-control state for a prototype or share link request.
type GateOutcome struct {
	Allowed     bool
	Locked      bool
	Expired     bool
	Revoked     bool
	NotFound    bool
	Protected   bool
	AccessMode  domain.AccessMode
	Project     *domain.Project
	Version     *domain.Version
	ShareLink   *domain.ShareLink
	AccessToken string // Verified visitor access token (used for subdomain forwarding)
}

// EvaluateProjectAccess checks project existence, expiration, version resolution, and visitor access credentials.
// IMPORTANT: Admin session cookies are intentionally NEVER accepted here so /raw/ stays strictly isolated.
func (v *Viewer) EvaluateProjectAccess(ctx context.Context, r *http.Request, slug string, versionNum int, shareToken string) (*GateOutcome, error) {
	if strings.TrimSpace(shareToken) != "" {
		return v.evaluateShareAccessWithOverride(ctx, r, shareToken, slug, versionNum)
	}

	now := v.nowFunc().UTC()
	proj, err := v.store.GetProjectBySlug(ctx, slug)
	if err != nil {
		if domain.IsCode(err, domain.ErrProjectNotFound) {
			return &GateOutcome{NotFound: true}, nil
		}
		return nil, err
	}

	if proj.IsExpired(now) {
		return &GateOutcome{
			Expired:    true,
			Project:    proj,
			AccessMode: proj.AccessMode,
			Protected:  proj.AccessMode != domain.AccessPublic,
		}, nil
	}

	ver, err := v.resolveVersion(ctx, proj, versionNum, nil)
	if err != nil {
		if domain.IsCode(err, domain.ErrVersionNotFound) {
			return &GateOutcome{NotFound: true, Project: proj}, nil
		}
		return nil, err
	}

	outcome := &GateOutcome{
		Project:    proj,
		Version:    ver,
		AccessMode: proj.AccessMode,
		Protected:  proj.AccessMode != domain.AccessPublic,
	}

	if proj.AccessMode == domain.AccessPublic {
		outcome.Allowed = true
		return outcome, nil
	}

	if tok, ok := v.verifyVisitorAccess(r, proj.ID, ""); ok {
		outcome.Allowed = true
		outcome.AccessToken = tok
		return outcome, nil
	}

	outcome.Locked = true
	return outcome, nil
}

// EvaluateShareAccess checks share link existence, revocation, expiration, project expiration,
// version resolution, and visitor access credentials.
func (v *Viewer) EvaluateShareAccess(ctx context.Context, r *http.Request, shareToken string) (*GateOutcome, error) {
	return v.evaluateShareAccessWithOverride(ctx, r, shareToken, "", 0)
}

func (v *Viewer) evaluateShareAccessWithOverride(ctx context.Context, r *http.Request, shareToken, expectedSlug string, overrideVerNum int) (*GateOutcome, error) {
	now := v.nowFunc().UTC()
	share, err := v.store.GetShareLinkByToken(ctx, shareToken)
	if err != nil {
		if domain.IsCode(err, domain.ErrShareNotFound) {
			return &GateOutcome{NotFound: true}, nil
		}
		return nil, err
	}

	if share.IsRevoked() {
		return &GateOutcome{
			Revoked:    true,
			ShareLink:  share,
			AccessMode: share.AccessMode,
			Protected:  true,
		}, nil
	}

	if share.IsExpired(now) {
		return &GateOutcome{
			Expired:    true,
			ShareLink:  share,
			AccessMode: share.AccessMode,
			Protected:  true,
		}, nil
	}

	proj, err := v.store.GetProjectByID(ctx, share.ProjectID)
	if err != nil {
		if domain.IsCode(err, domain.ErrProjectNotFound) {
			return &GateOutcome{NotFound: true}, nil
		}
		return nil, err
	}

	// Ensure a share token for project A cannot be reused to access /raw/project-B/...
	if expectedSlug != "" && proj.Slug != expectedSlug {
		return &GateOutcome{NotFound: true}, nil
	}

	if proj.IsExpired(now) {
		return &GateOutcome{
			Expired:    true,
			Project:    proj,
			ShareLink:  share,
			AccessMode: share.AccessMode,
			Protected:  true,
		}, nil
	}

	ver, err := v.resolveVersion(ctx, proj, overrideVerNum, share.VersionID)
	if err != nil {
		if domain.IsCode(err, domain.ErrVersionNotFound) {
			return &GateOutcome{NotFound: true, Project: proj, ShareLink: share}, nil
		}
		return nil, err
	}

	// If share link is pinned to a specific version, ensure /raw/ request cannot switch to another version.
	if share.VersionID != nil && ver.ID != *share.VersionID {
		return &GateOutcome{NotFound: true, Project: proj, ShareLink: share}, nil
	}

	protected := share.AccessMode != domain.AccessPublic || proj.AccessMode != domain.AccessPublic
	outcome := &GateOutcome{
		Project:    proj,
		Version:    ver,
		ShareLink:  share,
		AccessMode: share.AccessMode,
		Protected:  protected,
	}

	if share.AccessMode == domain.AccessPublic {
		outcome.Allowed = true
		return outcome, nil
	}

	if tok, ok := v.verifyVisitorAccess(r, proj.ID, share.ID); ok {
		outcome.Allowed = true
		outcome.AccessToken = tok
		return outcome, nil
	}

	outcome.Locked = true
	return outcome, nil
}

func (v *Viewer) resolveVersion(ctx context.Context, proj *domain.Project, versionNum int, pinnedVersionID *string) (*domain.Version, error) {
	if versionNum > 0 {
		return v.store.GetVersionByNum(ctx, proj.ID, versionNum)
	}
	if pinnedVersionID != nil && *pinnedVersionID != "" {
		return v.store.GetVersionByID(ctx, *pinnedVersionID)
	}
	if proj.ActiveVersionID != nil && *proj.ActiveVersionID != "" {
		return v.store.GetVersionByID(ctx, *proj.ActiveVersionID)
	}
	return nil, domain.NewError(domain.ErrVersionNotFound, "project has no active version")
}

func (v *Viewer) verifyVisitorAccess(r *http.Request, projectID, shareID string) (string, bool) {
	if v.accessSigner == nil || r == nil {
		return "", false
	}
	if _, err := v.accessSigner.VerifyRequest(r, projectID, shareID); err == nil {
		tok, _ := auth.ExtractAccessToken(r, projectID)
		return tok, true
	}
	// Support scoped access token query parameter for cross-origin subdomain preview mode.
	if qTok := strings.TrimSpace(r.URL.Query().Get("_ds_access")); qTok != "" {
		if _, err := v.accessSigner.Verify(qTok, projectID, shareID); err == nil {
			return qTok, true
		}
	}
	return "", false
}

func (v *Viewer) isAdminSession(r *http.Request) bool {
	if v.sessionMgr == nil || r == nil {
		return false
	}
	_, err := v.sessionMgr.VerifyRequest(r)
	return err == nil
}

// NowUTC returns the current UTC time (replaceable in tests).
func (v *Viewer) NowUTC() time.Time {
	return v.nowFunc().UTC()
}
