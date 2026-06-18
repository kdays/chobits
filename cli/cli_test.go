package cli

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"testing"

	"github.com/golang-migrate/migrate/v4"
	"github.com/golang-migrate/migrate/v4/database"
	dbstub "github.com/golang-migrate/migrate/v4/database/stub"
	"github.com/golang-migrate/migrate/v4/source"
	sourcestub "github.com/golang-migrate/migrate/v4/source/stub"
	"github.com/spf13/cobra"
)

func TestVersionCommand(t *testing.T) {
	var stdout bytes.Buffer
	err := Execute(context.Background(), Options{
		Name:        "sample",
		Args:        []string{"version"},
		Stdout:      &stdout,
		VersionText: func() string { return "sample dev\n" },
	})
	if err != nil {
		t.Fatalf("execute version command: %v", err)
	}
	if got := stdout.String(); got != "sample dev\n" {
		t.Fatalf("unexpected version output: %q", got)
	}
}

func TestCustomCommandReceivesCLIContext(t *testing.T) {
	ctx := context.Background()
	var stdout bytes.Buffer
	err := Execute(ctx, Options{
		Name:   "sample",
		Args:   []string{"--config", "custom.yaml", "debug", "status"},
		Stdout: &stdout,
		Configure: func(root *cobra.Command, c *Context) {
			root.AddCommand(Command(ctx, c, "debug <name>", "debug command", func(ctx context.Context, c *Context, cmd *cobra.Command, args []string) error {
				if len(args) != 1 {
					return fmt.Errorf("expected one arg")
				}
				_, _ = fmt.Fprintf(c.Stdout, "%s:%s", c.ConfigPath, args[0])
				return nil
			}))
		},
	})
	if err != nil {
		t.Fatalf("execute custom command: %v", err)
	}
	if got := stdout.String(); got != "custom.yaml:status" {
		t.Fatalf("unexpected custom command output: %q", got)
	}
}

func TestServerCommandRequiresServer(t *testing.T) {
	err := Execute(context.Background(), Options{
		Name: "sample",
		Args: []string{"server"},
	})
	if err == nil || !strings.Contains(err.Error(), "server command is not configured") {
		t.Fatalf("expected unconfigured server error, got %v", err)
	}
}

func TestAutoMigrateRegistersSkipFlag(t *testing.T) {
	var stdout bytes.Buffer
	root, c := NewRoot(context.Background(), Options{
		Name:        "sample",
		Args:        []string{"--skip-auto-migrate", "version"},
		Stdout:      &stdout,
		VersionText: func() string { return "sample dev\n" },
		Migrate: func(context.Context, *Context) (*migrate.Migrate, error) {
			t.Fatal("migrator should not be built for version command")
			return nil, nil
		},
		AutoMigrate: true,
	})

	if root.PersistentFlags().Lookup("skip-auto-migrate") == nil {
		t.Fatalf("expected skip-auto-migrate flag")
	}
	if err := root.Execute(); err != nil {
		t.Fatalf("execute version command: %v", err)
	}
	if !c.SkipAutoMigrate {
		t.Fatalf("expected CLI context to receive skip-auto-migrate")
	}
}

func TestEnsureMigratedRunsPendingMigrations(t *testing.T) {
	m, db := newStubMigrator(t, database.NilVersion, false)
	err := EnsureMigrated(context.Background(), testCLIContext(), func(context.Context, *Context) (*migrate.Migrate, error) {
		return m, nil
	})
	if err != nil {
		t.Fatalf("ensure migrated: %v", err)
	}
	if db.CurrentVersion != 2 {
		t.Fatalf("current version = %d, want 2", db.CurrentVersion)
	}
	if !db.EqualSequence([]string{"CREATE 1", "CREATE 2"}) {
		t.Fatalf("unexpected migration sequence: %#v", db.MigrationSequence)
	}
}

func TestEnsureMigratedSkipAutoMigrate(t *testing.T) {
	m, db := newStubMigrator(t, database.NilVersion, false)
	c := testCLIContext()
	c.SkipAutoMigrate = true

	err := EnsureMigrated(context.Background(), c, func(context.Context, *Context) (*migrate.Migrate, error) {
		return m, nil
	})
	if err != nil {
		t.Fatalf("ensure migrated: %v", err)
	}
	if db.CurrentVersion != database.NilVersion {
		t.Fatalf("current version = %d, want nil version", db.CurrentVersion)
	}
	if len(db.MigrationSequence) != 0 {
		t.Fatalf("migration sequence = %#v, want empty", db.MigrationSequence)
	}
}

func TestEnsureMigratedRejectsDirtyDatabase(t *testing.T) {
	m, db := newStubMigrator(t, 1, true)

	err := EnsureMigrated(context.Background(), testCLIContext(), func(context.Context, *Context) (*migrate.Migrate, error) {
		return m, nil
	})
	if err == nil || !strings.Contains(err.Error(), "dirty") {
		t.Fatalf("expected dirty migration error, got %v", err)
	}
	if len(db.MigrationSequence) != 0 {
		t.Fatalf("migration sequence = %#v, want empty", db.MigrationSequence)
	}
}

func testCLIContext() *Context {
	return &Context{Logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
}

func newStubMigrator(t *testing.T, version int, dirty bool) (*migrate.Migrate, *dbstub.Stub) {
	t.Helper()

	migrations := source.NewMigrations()
	for _, version := range []uint{1, 2} {
		migrations.Append(&source.Migration{Version: version, Direction: source.Up, Identifier: fmt.Sprintf("CREATE %d", version)})
		migrations.Append(&source.Migration{Version: version, Direction: source.Down, Identifier: fmt.Sprintf("DROP %d", version)})
	}

	srcDrv, err := (&sourcestub.Stub{}).Open("")
	if err != nil {
		t.Fatalf("open source stub: %v", err)
	}
	srcDrv.(*sourcestub.Stub).Migrations = migrations

	dbDrv, err := (&dbstub.Stub{}).Open("")
	if err != nil {
		t.Fatalf("open database stub: %v", err)
	}
	db := dbDrv.(*dbstub.Stub)
	if err := db.SetVersion(version, dirty); err != nil {
		t.Fatalf("set database version: %v", err)
	}

	m, err := migrate.NewWithInstance("stub", srcDrv, "", db)
	if err != nil {
		t.Fatalf("new migrate instance: %v", err)
	}
	return m, db
}
