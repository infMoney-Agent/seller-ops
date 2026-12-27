package auth

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"time"
)

type APIError struct {
	Status       int
	Message      string
	ClearSession bool
	Plain        bool
}

func (e APIError) Error() string { return e.Message }

type Result struct {
	Status int
	Data   any
}

func DecodeBody(body map[string]any, dst any) error {
	raw, err := json.Marshal(body)
	if err != nil {
		return APIError{Status: 400, Message: "invalid request"}
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if err = d.Decode(dst); err != nil {
		return APIError{Status: 400, Message: "invalid request"}
	}
	return nil
}
func (s *Service) SessionToken(r *http.Request) string { return s.readCookie(r, SessionCookie) }
func (s *Service) AuthenticateToken(ctx context.Context, token string) (Principal, error) {
	var a Principal
	if token == "" {
		return a, APIError{Status: 401, Message: "sign in required"}
	}
	var userOrg, tenantOrg string
	err := s.db.QueryRowContext(ctx, `SELECT s.user_id,COALESCE(m.tenant_id,0),COALESCE(m.role,''),COALESCE(u.casdoor_org,''),COALESCE(t.casdoor_org,'') FROM sessions s JOIN users u ON u.id=s.user_id LEFT JOIN memberships m ON m.user_id=s.user_id LEFT JOIN tenants t ON t.id=m.tenant_id WHERE s.token_hash=? AND s.expires_at>UTC_TIMESTAMP(6)`, HashToken(token)).Scan(&a.UserID, &a.TenantID, &a.Role, &userOrg, &tenantOrg)
	if errors.Is(err, sql.ErrNoRows) {
		return a, APIError{Status: 401, Message: "session expired"}
	}
	if err != nil {
		return a, err
	}
	if s.sharedVerifier != nil && a.TenantID != 0 {
		if userOrg == "" || userOrg != tenantOrg {
			_, _ = s.db.ExecContext(ctx, "DELETE FROM sessions WHERE token_hash=?", HashToken(token))
			return a, APIError{Status: 401, Message: "company identity changed; please sign in again", ClearSession: true}
		}
	}
	return a, nil
}

// SessionMaintenance periodically prunes expired sessions in bounded batches.
func (s *Service) SessionMaintenance(ctx context.Context) {
	const pruneSQL = "DELETE FROM sessions WHERE expires_at <= UTC_TIMESTAMP(6) LIMIT 1000"
	_, _ = s.db.ExecContext(ctx, pruneSQL)
	ticker := time.NewTicker(15 * time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			_, _ = s.db.ExecContext(ctx, pruneSQL)
		}
	}
}
func (s *Service) RegistrationEnabled() bool { return s.registration != nil }

func (s *Service) ClearSessionCookie(w http.ResponseWriter) { s.cookie(w, SessionCookie, "", -1) }
