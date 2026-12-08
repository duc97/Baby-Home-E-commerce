package service_test

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/duc97/Baby-Home-E-commerce/backend/services/payment/internal/service"
)

type codEnv struct {
	t     *testing.T
	pool  *pgxpool.Pool
	svc   *service.Payment
	staff string
}

func newCOD(t *testing.T) *codEnv {
	pool, _, svc := setup(t)
	return &codEnv{t: t, pool: pool, svc: svc, staff: uuid.NewString()}
}

func soon() time.Time { return time.Now().Add(10 * time.Minute) }

func (e *codEnv) exec(sql string, args ...any) {
	e.t.Helper()
	if _, err := e.pool.Exec(ctx, sql, args...); err != nil {
		e.t.Fatal(err)
	}
}
