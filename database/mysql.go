package database

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	_ "github.com/go-sql-driver/mysql"
	"github.com/kdays/chobits/config"
)

func OpenMySQL(ctx context.Context, cfg config.MySQL) (*sql.DB, error) {
	dsn, err := cfg.DSNString()
	if err != nil {
		return nil, err
	}
	// go-sql-driver prepares, executes, and closes on every query. Short
	// polls then flood COM_STMT_PREPARE. interpolateParams uses COM_QUERY
	// instead. JSON columns must be bound as UTF-8 strings, not []byte.
	dsn = ensureInterpolateParams(dsn)

	db, err := sql.Open("mysql", dsn)
	if err != nil {
		return nil, fmt.Errorf("open mysql: %w", err)
	}

	maxOpen := cfg.MaxOpenConns
	if maxOpen == 0 {
		maxOpen = 25
	}
	maxIdle := cfg.MaxIdleConns
	if maxIdle == 0 {
		maxIdle = 10
	}
	lifetime := time.Duration(cfg.ConnMaxLifetimeSeconds) * time.Second
	if lifetime <= 0 {
		lifetime = 5 * time.Minute
	}
	db.SetMaxOpenConns(maxOpen)
	db.SetMaxIdleConns(maxIdle)
	db.SetConnMaxLifetime(lifetime)

	if ctx == nil {
		ctx = context.Background()
	}
	if err := db.PingContext(ctx); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("ping mysql: %w", err)
	}
	return db, nil
}

func ensureInterpolateParams(dsn string) string {
	if strings.Contains(strings.ToLower(dsn), "interpolateparams=") {
		return dsn
	}
	if strings.Contains(dsn, "?") {
		return dsn + "&interpolateParams=true"
	}
	return dsn + "?interpolateParams=true"
}
