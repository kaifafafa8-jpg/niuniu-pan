// Command server is the API service for every domain; routing is per Host.
package main

import (
	"database/sql"
	"encoding/hex"
	"errors"
	"log"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/go-sql-driver/mysql"
	"github.com/golang-migrate/migrate/v4"
	migratemysql "github.com/golang-migrate/migrate/v4/database/mysql"
	"github.com/golang-migrate/migrate/v4/source/iofs"

	"github.com/kaifafafa8-jpg/niuniu-pan/internal/drive"
	"github.com/kaifafafa8-jpg/niuniu-pan/internal/httpx"
	"github.com/kaifafafa8-jpg/niuniu-pan/internal/sign"
	"github.com/kaifafafa8-jpg/niuniu-pan/internal/user"
	"github.com/kaifafafa8-jpg/niuniu-pan/migrations"
)

// Nginx on the same machine terminates TLS and proxies here.
const listenAddr = "127.0.0.1:8080"

func main() {
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, nil)))
	master, err := hex.DecodeString(os.Getenv("SIGN_MASTER_KEY"))
	if err != nil || len(master) < 32 {
		log.Fatal("SIGN_MASTER_KEY must be at least 32 bytes, hex encoded")
	}
	driveHost := strings.ToLower(os.Getenv("DRIVE_HOST"))
	if driveHost == "" {
		log.Fatal("DRIVE_HOST is required")
	}
	staticHost := strings.ToLower(os.Getenv("STATIC_HOST"))
	if staticHost == "" {
		log.Fatal("STATIC_HOST is required")
	}
	db, err := openDB(os.Getenv("MYSQL_DSN"))
	if err != nil {
		log.Fatal(err)
	}
	srv := &http.Server{
		Addr:              listenAddr,
		Handler:           newServer(db, driveHost, staticHost, master, time.Now),
		ReadHeaderTimeout: 10 * time.Second,
	}
	log.Fatal(srv.ListenAndServe())
}

// newServer wires every route. A route not registered here for its Host answers 404 (rule 26 whitelist).
func newServer(db *sql.DB, driveHost, staticHost string, signMaster []byte, now func() time.Time) http.Handler {
	users := &user.Handler{
		Store:       &user.Store{DB: db},
		Now:         now,
		DiscoverKey: sign.Key(signMaster, "discover"),
		AuthFails:   httpx.NewLimiter(30, time.Minute, now),
		Creates:     httpx.NewLimiter(200, time.Minute, now),
	}
	drives := &drive.Handler{Store: &drive.Store{DB: db}, Now: now, StaticHost: staticHost}
	origin := "https://" + driveHost
	// authed is a drive-domain endpoint behind Origin check, auth and ban check, in the contract's order.
	authed := func(h http.HandlerFunc) http.Handler { return httpx.CheckOrigin(origin, users.Auth(h)) }
	mux := http.NewServeMux()
	mux.Handle("POST "+driveHost+"/api/v1/users", httpx.CheckOrigin(origin, http.HandlerFunc(users.CreateUser)))
	mux.Handle("POST "+driveHost+"/api/v1/sessions", httpx.CheckOrigin(origin, http.HandlerFunc(users.CreateSession)))
	mux.Handle("GET "+driveHost+"/api/v1/me", authed(users.GetMe))
	mux.Handle("POST "+driveHost+"/api/v1/saves", authed(drives.CreateSave))
	mux.Handle("GET "+driveHost+"/api/v1/saves", authed(drives.ListSaves))
	mux.Handle("DELETE "+driveHost+"/api/v1/saves/{folder_id}", authed(drives.DeleteSave))
	mux.Handle("GET "+driveHost+"/api/v1/saves/{folder_id}/videos", authed(drives.ListVideos))
	mux.HandleFunc("/", httpx.NotFound)
	return httpx.Log(httpx.CanonicalPath(mux))
}

// openDB forces UTC on both the driver and the MySQL session, then applies pending migrations.
// Migrations run at startup because there is exactly one API instance.
func openDB(dsn string) (*sql.DB, error) {
	cfg, err := mysql.ParseDSN(dsn)
	if err != nil {
		return nil, err
	}
	cfg.ParseTime = true
	cfg.Loc = time.UTC
	if cfg.Params == nil {
		cfg.Params = map[string]string{}
	}
	cfg.Params["time_zone"] = "'+00:00'"
	if err := migrateUp(*cfg); err != nil {
		return nil, err
	}
	return sql.Open("mysql", cfg.FormatDSN())
}

// migrateUp uses its own connection because migrations need multiStatements, which the app pool must not have.
func migrateUp(cfg mysql.Config) error {
	cfg.MultiStatements = true
	db, err := sql.Open("mysql", cfg.FormatDSN())
	if err != nil {
		return err
	}
	defer db.Close()
	driver, err := migratemysql.WithInstance(db, &migratemysql.Config{})
	if err != nil {
		return err
	}
	src, err := iofs.New(migrations.FS, ".")
	if err != nil {
		return err
	}
	m, err := migrate.NewWithInstance("iofs", src, "mysql", driver)
	if err != nil {
		return err
	}
	if err := m.Up(); err != nil && !errors.Is(err, migrate.ErrNoChange) {
		return err
	}
	return nil
}
