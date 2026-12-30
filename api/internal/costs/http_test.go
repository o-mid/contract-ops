package costs

import (
	"context"
	"database/sql"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	_ "github.com/jackc/pgx/v5/stdlib"

	"github.com/o-mid/contract-ops/api/internal/httpapi"
	"github.com/o-mid/contract-ops/api/internal/platform/auth"
	"github.com/o-mid/contract-ops/api/internal/platform/db"
	"github.com/o-mid/contract-ops/api/internal/platform/migrate"
)

func TestListRejectsAnInvalidCursor(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	if err := auth.NewStore(pool).EnsureBootstrap(ctx, "co_local_dev_key_not_for_production"); err != nil {
		t.Fatal(err)
	}

	handler := httpapi.NewServer(nil, httpapi.Options{
		Logger:       slog.New(slog.NewTextHandler(io.Discard, nil)),
		Authenticate: auth.Middleware(auth.NewStore(pool).Resolve),
		Register:     NewHandler(NewStore(pool)).Routes,
	}).Handler()

	request := httptest.NewRequest(http.MethodGet, "/v1/costs?cursor=not-a-cursor", nil)
	request.Header.Set("Authorization", "Bearer co_local_dev_key_not_for_production")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusBadRequest {
		t.Fatalf("status = %d body %s", response.Code, response.Body.String())
	}
}

func TestListRejectsALongConnectionID(t *testing.T) {
	handler := chi.NewRouter()
	NewHandler(nil).Routes(handler)

	request := httptest.NewRequest(http.MethodGet, "/v1/costs?connection_id="+strings.Repeat("a", 129), nil)
	request = request.WithContext(auth.WithWorkspace(request.Context(), auth.LocalWorkspaceID))
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusBadRequest {
		t.Fatalf("status = %d body %s", response.Code, response.Body.String())
	}
}

func testPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	base := os.Getenv("TEST_DATABASE_URL")
	if base == "" {
		t.Skip("TEST_DATABASE_URL is not set")
	}
	ctx := context.Background()
	admin, err := sql.Open("pgx", base)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = admin.ExecContext(context.Background(), `DROP DATABASE IF EXISTS contract_ops_costs_test WITH (FORCE)`)
		_ = admin.Close()
	})
	if err := admin.PingContext(ctx); err != nil {
		t.Fatal(err)
	}
	_, _ = admin.ExecContext(ctx, `DROP DATABASE IF EXISTS contract_ops_costs_test WITH (FORCE)`)
	if _, err := admin.ExecContext(ctx, `CREATE DATABASE contract_ops_costs_test`); err != nil {
		t.Fatal(err)
	}
	parsed, err := url.Parse(base)
	if err != nil {
		t.Fatal(err)
	}
	parsed.Path = "/contract_ops_costs_test"
	sqlDB, err := sql.Open("pgx", parsed.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := sqlDB.Close(); err != nil {
			t.Error(err)
		}
	})
	if err := migrate.Up(ctx, sqlDB); err != nil {
		t.Fatal(err)
	}
	pool, err := db.Open(ctx, parsed.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return pool
}
