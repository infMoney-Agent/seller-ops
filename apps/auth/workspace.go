package main

import (
	"context"
	"database/sql"
	"google.golang.org/protobuf/proto"
	authv1 "seller-ops/contracts/sellerops/auth/v1"
	"seller-ops/server/internal/auth"
)

func (s *server) sessionUsecase(ctx context.Context, a auth.Principal) (*authv1.SessionProfile, error) {
	// workspaces is kept for clients still rendering a workspace selector.
	rows, err := s.db.QueryContext(ctx, `SELECT u.name,u.email,u.email_verified,COALESCE(t.id,0),COALESCE(t.name,''),COALESCE(m.role,'') FROM users u LEFT JOIN memberships m ON m.user_id=u.id LEFT JOIN tenants t ON t.id=m.tenant_id WHERE u.id=? ORDER BY t.id`, a.UserID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var name, email string
	var verified, found bool
	workspaces := []*authv1.Workspace{}
	for rows.Next() {
		var id int64
		var workspaceName, workspaceRole string
		if err := rows.Scan(&name, &email, &verified, &id, &workspaceName, &workspaceRole); err != nil {
			return nil, err
		}
		found = true
		if id > 0 {
			workspaces = append(workspaces, &authv1.Workspace{
				Id:   proto.Int64(id),
				Name: proto.String(workspaceName),
				Role: proto.String(workspaceRole),
			})
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if !found {
		return nil, sql.ErrNoRows
	}
	return &authv1.SessionProfile{
		Id:            proto.Int64(a.UserID),
		Name:          proto.String(name),
		Email:         proto.String(email),
		EmailVerified: proto.Bool(verified),
		WorkspaceId:   proto.Int64(a.TenantID),
		Role:          proto.String(a.Role),
		Workspaces:    workspaces,
	}, nil
}
