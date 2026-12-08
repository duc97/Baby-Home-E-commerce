package main

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/postgres/pgtest"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/content/migrations"
)

func TestSeedingTwiceChangesNothingTheSecondTimeAndOnlyLocalDatabasesAreSeeded(t *testing.T) {
	if err := run("postgres://content_app@db.example.com/content"); err == nil {
		t.Error("a database that is not on this machine must be refused")
	}
	file := pgtest.Start(t, "../../../infra/postgres/init/02-service-databases.sh", "content", migrations.FS)
	b, err := os.ReadFile(file.Path())
	if err != nil {
		t.Fatal(err)
	}
	dsn := strings.TrimSpace(string(b))
	for range 2 {
		if err := run(dsn); err != nil {
			t.Fatal(err)
		}
	}
	conn, err := pgx.Connect(context.Background(), dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close(context.Background()) }()
	var a, tr int
	if err := conn.QueryRow(context.Background(), `SELECT (SELECT count(*) FROM articles WHERE status = 'PUBLISHED'), (SELECT count(*) FROM article_translations)`).Scan(&a, &tr); err != nil || a != 3 || tr != 4 {
		t.Errorf("%d articles, %d translations, %v", a, tr, err)
	}
}
