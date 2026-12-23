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

	"github.com/kaifafafa8-jpg/niuniu-pan/internal/discover"
	"github.com/kaifafafa8-jpg/niuniu-pan/internal/drive"
	"github.com/kaifafafa8-jpg/niuniu-pan/internal/httpx"
	"github.com/kaifafafa8-jpg/niuniu-pan/internal/kol"
	"github.com/kaifafafa8-jpg/niuniu-pan/internal/media"
	"github.com/kaifafafa8-jpg/niuniu-pan/internal/sign"
	"github.com/kaifafafa8-jpg/niuniu-pan/internal/user"
	"github.com/kaifafafa8-jpg/niuniu-pan/migrations"
)

// Nginx on the same machine terminates TLS and proxies here.
const listenAddr = "127.0.0.1:8080"

// config is everything read from the environment; secrets never live in the repository.
type config struct {
	driveHost, discoverHost, staticHost string
	// cdnHost is domain3 (paid HLS segments); cdnKey is its type-A auth key (shape unverified until T9).
	cdnHost, cdnKey string
	signMaster      []byte
	contentKey      []byte // opens videos.enc_key
	// videos is the private COS bucket, public the public one; the API only deletes from them (segments
	// of deleted videos, media of deleted posts) and, in the public one, copies the images an edit keeps.
	videos, public media.Bucket
}

func main() {
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, nil)))
	cfg := config{
		driveHost:    strings.ToLower(os.Getenv("DRIVE_HOST")),
		discoverHost: strings.ToLower(os.Getenv("DISCOVER_HOST")),
		staticHost:   strings.ToLower(os.Getenv("STATIC_HOST")),
		cdnHost:      strings.ToLower(os.Getenv("CDN_HOST")),
		cdnKey:       os.Getenv("CDN_AUTH_KEY"),
	}
	for _, v := range [][2]string{{"DRIVE_HOST", cfg.driveHost}, {"DISCOVER_HOST", cfg.discoverHost}, {"STATIC_HOST", cfg.staticHost},
		{"CDN_HOST", cfg.cdnHost}, {"CDN_AUTH_KEY", cfg.cdnKey}, {"COS_VIDEO_BUCKET", os.Getenv("COS_VIDEO_BUCKET")},
		{"COS_PUBLIC_BUCKET", os.Getenv("COS_PUBLIC_BUCKET")}, {"COS_SECRET_ID", os.Getenv("COS_SECRET_ID")}, {"COS_SECRET_KEY", os.Getenv("COS_SECRET_KEY")}} {
		if v[1] == "" {
			log.Fatal(v[0] + " is required")
		}
	}
	var err error
	if cfg.signMaster, err = hex.DecodeString(os.Getenv("SIGN_MASTER_KEY")); err != nil || len(cfg.signMaster) < 32 {
		log.Fatal("SIGN_MASTER_KEY must be at least 32 bytes, hex encoded")
	}
	if cfg.contentKey, err = hex.DecodeString(os.Getenv("CONTENT_MASTER_KEY")); err != nil || len(cfg.contentKey) != 32 {
		log.Fatal("CONTENT_MASTER_KEY must be exactly 32 bytes, hex encoded")
	}
	if cfg.videos, err = media.NewCOS(os.Getenv("COS_VIDEO_BUCKET"), os.Getenv("COS_SECRET_ID"), os.Getenv("COS_SECRET_KEY")); err != nil {
		log.Fatal("COS_VIDEO_BUCKET: ", err)
	}
	if cfg.public, err = media.NewCOS(os.Getenv("COS_PUBLIC_BUCKET"), os.Getenv("COS_SECRET_ID"), os.Getenv("COS_SECRET_KEY")); err != nil {
		log.Fatal("COS_PUBLIC_BUCKET: ", err)
	}
	db, err := openDB(os.Getenv("MYSQL_DSN"))
	if err != nil {
		log.Fatal(err)
	}
	srv := &http.Server{
		Addr:              listenAddr,
		Handler:           newServer(db, cfg, time.Now),
		ReadHeaderTimeout: 10 * time.Second,
	}
	log.Fatal(srv.ListenAndServe())
}

// newServer wires every route. A route not registered here for its Host answers 404 (rule 26 whitelist).
func newServer(db *sql.DB, cfg config, now func() time.Time) http.Handler {
	userStore := &user.Store{DB: db}
	authFails := httpx.NewLimiter(30, time.Minute, now) // every 401 of an IP, user and KOL side alike
	users := &user.Handler{
		Store:       userStore,
		Now:         now,
		DiscoverKey: sign.Key(cfg.signMaster, "discover"),
		AuthFails:   authFails,
		Creates:     httpx.NewLimiter(200, time.Minute, now),
	}
	kols := &kol.Handler{
		Store:      &kol.Store{DB: db},
		Now:        now,
		StaticHost: cfg.staticHost,
		UploadURL:  "https://upload." + cfg.driveHost + "/files/",
		UploadKey:  sign.Key(cfg.signMaster, "upload"),
		AuthFails:  authFails,
		LoginFails: httpx.NewLimiter(5, 10*time.Minute, now),
		Videos:     cfg.videos,
		Public:     cfg.public,
		PostDirKey: sign.Key(cfg.signMaster, "post-dir"),
	}
	drives := &drive.Handler{
		Store:      &drive.Store{DB: db},
		Users:      userStore,
		Now:        now,
		StaticHost: cfg.staticHost,
		DriveHost:  cfg.driveHost,
		CDNHost:    cfg.cdnHost,
		CDNKey:     cfg.cdnKey,
		M3u8Key:    sign.Key(cfg.signMaster, "m3u8"),
		KeyKey:     sign.Key(cfg.signMaster, "key"),
		ContentKey: cfg.contentKey,
	}
	discovers := &discover.Handler{
		Store:       &discover.Store{DB: db},
		Users:       userStore,
		Now:         now,
		StaticHost:  cfg.staticHost,
		PostDirKey:  sign.Key(cfg.signMaster, "post-dir"),
		DiscoverKey: sign.Key(cfg.signMaster, "discover"),
		AuthFails:   authFails,
	}
	driveHost := cfg.driveHost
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
	mux.Handle("PUT "+driveHost+"/api/v1/saves/{folder_id}/pin", authed(drives.PinFolder))
	mux.Handle("DELETE "+driveHost+"/api/v1/saves/{folder_id}/pin", authed(drives.UnpinFolder))
	mux.Handle("GET "+driveHost+"/api/v1/folders/{folder_id}", authed(drives.GetFolder))
	mux.Handle("GET "+driveHost+"/api/v1/videos/{video_id}/play", httpx.NoStore(authed(drives.Play)))
	// No Origin check on /hls/: any player may fetch it, the URL signature is the auth (rule 13).
	mux.Handle("GET "+driveHost+"/api/v1/hls/{name}", httpx.NoStore(http.HandlerFunc(drives.HLS)))
	// The KOL back office (page and API) has its own host, so its localStorage is out of reach of the
	// user shell on the drive host, and the other way round.
	kolHost := "kol." + driveHost
	kolOrigin := "https://" + kolHost
	kolAuthed := func(h http.HandlerFunc) http.Handler { return httpx.CheckOrigin(kolOrigin, kols.Auth(h)) }
	mux.Handle("POST "+kolHost+"/api/v1/kol/login", httpx.CheckOrigin(kolOrigin, http.HandlerFunc(kols.Login)))
	mux.Handle("GET "+kolHost+"/api/v1/kol/me", kolAuthed(kols.GetMe))
	mux.Handle("PATCH "+kolHost+"/api/v1/kol/me", kolAuthed(kols.PatchMe))
	mux.Handle("POST "+kolHost+"/api/v1/kol/me/avatar-upload", kolAuthed(kols.AvatarUpload))
	mux.Handle("GET "+kolHost+"/api/v1/kol/folders", kolAuthed(kols.ListFolders))
	mux.Handle("POST "+kolHost+"/api/v1/kol/folders", kolAuthed(kols.CreateFolder))
	mux.Handle("PATCH "+kolHost+"/api/v1/kol/folders/{folder_id}", kolAuthed(kols.RenameFolder))
	mux.Handle("DELETE "+kolHost+"/api/v1/kol/folders/{folder_id}", kolAuthed(kols.DeleteFolder))
	mux.Handle("GET "+kolHost+"/api/v1/kol/folders/{folder_id}/videos", kolAuthed(kols.ListVideos))
	mux.Handle("POST "+kolHost+"/api/v1/kol/folders/{folder_id}/videos", kolAuthed(kols.CreateVideo))
	mux.Handle("PATCH "+kolHost+"/api/v1/kol/videos/{video_id}", kolAuthed(kols.RenameVideo))
	mux.Handle("DELETE "+kolHost+"/api/v1/kol/videos/{video_id}", kolAuthed(kols.DeleteVideo))
	mux.Handle("POST "+kolHost+"/api/v1/kol/videos/{video_id}/cover-upload", kolAuthed(kols.CoverUpload))
	mux.Handle("PUT "+kolHost+"/api/v1/kol/folders/{folder_id}/video-order", kolAuthed(kols.SetVideoOrder))
	mux.Handle("GET "+kolHost+"/api/v1/kol/posts", kolAuthed(kols.ListPosts))
	mux.Handle("POST "+kolHost+"/api/v1/kol/posts", kolAuthed(kols.CreatePost))
	mux.Handle("PUT "+kolHost+"/api/v1/kol/posts/{post_id}/hidden", kolAuthed(kols.SetPostHidden))
	mux.Handle("PUT "+kolHost+"/api/v1/kol/posts/{post_id}/pinned", kolAuthed(kols.SetPostPinned))
	mux.Handle("PUT "+kolHost+"/api/v1/kol/posts/{post_id}", kolAuthed(kols.EditPost))
	mux.Handle("DELETE "+kolHost+"/api/v1/kol/posts/{post_id}", kolAuthed(kols.DeletePost))
	// The discover domain is same-origin with its iframe page: no Origin check and no CORS (contract).
	discoverHost := cfg.discoverHost
	mux.HandleFunc("GET "+discoverHost+"/api/v1/feed", discovers.Feed)
	mux.HandleFunc("GET "+discoverHost+"/api/v1/follows", discovers.ListFollows)
	mux.HandleFunc("GET "+discoverHost+"/api/v1/kols/{kol_id}", discovers.GetKol)
	mux.HandleFunc("PUT "+discoverHost+"/api/v1/kols/{kol_id}/follow", discovers.Follow)
	mux.HandleFunc("DELETE "+discoverHost+"/api/v1/kols/{kol_id}/follow", discovers.Unfollow)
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
