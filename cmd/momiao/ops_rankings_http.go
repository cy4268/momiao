package main

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/cy4268/momiao/internal/identity"
	"github.com/cy4268/momiao/internal/platform"
	"github.com/cy4268/momiao/internal/rankings"
	"github.com/jackc/pgx/v5"
)

const (
	opsRankingsPath      = "/api/v1/ops/rankings"
	opsRankingsFlushPath = opsRankingsPath + "/flush"
)

func opsRankingsRoute(path string) bool {
	return path == opsRankingsPath || path == opsRankingsFlushPath
}

func newOpsRankingsHandler(service *rankings.Service, store *platform.Store) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		user, ok := identity.UserFromContext(r.Context())
		if !ok {
			walletError(w, 401, "AUTH_UNAUTHORIZED")
			return
		}
		if user.Role < 10 {
			walletError(w, 403, "OPS_FORBIDDEN")
			return
		}
		if service == nil || store == nil {
			walletError(w, 503, "OPS_UNAVAILABLE")
			return
		}
		flush := r.URL.Path == opsRankingsFlushPath && r.Method == http.MethodPost
		if !flush && (r.URL.Path != opsRankingsPath || r.Method != http.MethodGet) {
			walletError(w, 404, "NOT_FOUND")
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
		defer cancel()
		result := map[string]bool{"flushed": true}
		err := store.WithTx(ctx, func(tx pgx.Tx) error {
			if err := platform.RequireLocalOpsAdmin(ctx, tx, user.ID); err != nil {
				return err
			}
			if flush {
				return platform.RecordOpsChange(ctx, tx, user.ID, "RANKINGS_CACHE_FLUSH", "rankings_cache", "rankings", nil, result)
			}
			return nil
		})
		if errors.Is(err, platform.ErrCatalogForbidden) {
			walletError(w, 403, "OPS_FORBIDDEN")
			return
		}
		if err != nil {
			writeOpsError(w, err)
			return
		}
		if flush {
			service.Flush()
			walletSuccess(w, result)
			return
		}
		walletSuccess(w, service.OpsReadModel())
	})
}
