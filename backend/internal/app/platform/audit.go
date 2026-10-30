package platform

import (
	"context"
	"log/slog"
)

func (s *Server) audit(ctx context.Context, presenceID, actor, action string, payload any) {
	if presenceID == "" {
		return
	}
	if err := s.cat.InsertAudit(ctx, presenceID, actor, action, payload); err != nil {
		slog.Warn("presence audit", "presence", presenceID, "action", action, "err", err)
	}
}
