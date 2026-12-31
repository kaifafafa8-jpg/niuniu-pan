// Command server is the API service for every domain; routing is per Host.
package main

import (
	"context"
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

	"github.com/kaifafafa8-jpg/niuniu-pan/internal/admin"
	"github.com/kaifafafa8-jpg/niuniu-pan/internal/discover"
	"github.com/kaifafafa8-jpg/niuniu-pan/internal/domains"
	"github.com/kaifafafa8-jpg/niuniu-pan/internal/drive"
	"github.com/kaifafafa8-jpg/niuniu-pan/internal/httpx"
	"github.com/kaifafafa8-jpg/niuniu-pan/internal/kol"
	"github.com/kaifafafa8-jpg/niuniu-pan/internal/media"
	"github.com/kaifafafa8-jpg/niuniu-pan/internal/post"
	"github.com/kaifafafa8-jpg/niuniu-pan/internal/review"
	"github.com/kaifafafa8-jpg/niuniu-pan/internal/sign"
	"github.com/kaifafafa8-jpg/niuniu-pan/internal/staff"
	"github.com/kaifafafa8-jpg/niuniu-pan/internal/user"
	"github.com/kaifafafa8-jpg/niuniu-pan/migrations"
)

// Nginx on the same machine terminates TLS and proxies here.
const listenAddr = "127.0.0.1:8080"

// config is everything read from the environment; secrets never live in the repository.
type config struct {
	// domains knows the drive and find domains it may serve, and which ones are in use (contract "换域名").
	domains      *domains.Handler
	backupHosts  []string
	backendHost  string
	videoAuthKey string // type-A, unverified until T9
	signMaster   []byte
	contentKey   []byte // opens videos.enc_key and derives the keys of the pictures
	// videos is the Tencent COS bucket, static the Aliyun OSS one; the API only deletes from them what a write leaves
	// without a row.
	videos, static media.Bucket
}

func main() {
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, nil)))
	cfg := config{backupHosts: split(hostEnv("BACKUP_HOSTS")), backendHost: hostEnv("BACKEND_HOST"), videoAuthKey: mustEnv("VIDEO_AUTH_KEY")}
	var err error
	if cfg.signMaster, err = hex.DecodeString(mustEnv("SIGN_MASTER_KEY")); err != nil || len(cfg.signMaster) < 32 {
		log.Fatal("SIGN_MASTER_KEY must be at least 32 bytes, hex encoded")
	}
	if cfg.contentKey, err = hex.DecodeString(mustEnv("CONTENT_MASTER_KEY")); err != nil || len(cfg.contentKey) != 32 {
		log.Fatal("CONTENT_MASTER_KEY must be exactly 32 bytes, hex encoded")
	}
	if cfg.videos, err = media.NewCOS(mustEnv("COS_VIDEO_BUCKET"), mustEnv("COS_SECRET_ID"), mustEnv("COS_SECRET_KEY")); err != nil {
		log.Fatal("COS_VIDEO_BUCKET: ", err)
	}
	cfg.static = media.NewOSS(hostEnv("OSS_HOST"), mustEnv("OSS_REGION"), mustEnv("OSS_BUCKET"), mustEnv("OSS_ACCESS_KEY_ID"), mustEnv("OSS_ACCESS_KEY_SECRET"))
	db, err := openDB(os.Getenv("MYSQL_DSN"))
	if err != nil {
		log.Fatal(err)
	}
	cfg.domains = newDomains(db, cfg)
	if err := cfg.domains.Refresh(context.Background()); err != nil {
		log.Fatal("domains: ", err)
	}
	go cfg.domains.Poll(context.Background())
	go cfg.domains.Publish(context.Background())
	posts := &post.Store{DB: db, Now: time.Now, Films: cfg.videos, Static: cfg.static}
	go func() {
		for range time.Tick(time.Minute) {
			if err := posts.CancelDead(context.Background()); err != nil {
				slog.Error("cancel dead submissions", "err", err.Error())
			}
		}
	}()
	srv := &http.Server{
		Addr:              listenAddr,
		Handler:           newServer(db, cfg, posts, time.Now),
		ReadHeaderTimeout: 10 * time.Second,
	}
	log.Fatal(srv.ListenAndServe())
}

func mustEnv(name string) string {
	v := os.Getenv(name)
	if v == "" {
		log.Fatal(name + " is required")
	}
	return v
}

func hostEnv(name string) string { return strings.ToLower(mustEnv(name)) }

// split takes a list of names apart. An empty name between two commas must not become a route: a pattern without a
// host serves every domain.
func split(v string) []string {
	return strings.FieldsFunc(v, func(r rune) bool { return r == ',' || r == ' ' })
}

func newDomains(db *sql.DB, cfg config) *domains.Handler {
	if len(cfg.backupHosts) == 0 {
		log.Fatal("BACKUP_HOSTS names no domain")
	}
	// These addresses go onto every phone.
	bucketURL := strings.TrimSuffix(mustEnv("BACKUP_BUCKET"), "/")
	if !strings.HasPrefix(bucketURL, "https://") {
		log.Fatal("BACKUP_BUCKET must start with https://")
	}
	bucket, err := media.NewCOS(bucketURL, mustEnv("COS_SECRET_ID"), mustEnv("COS_SECRET_KEY"))
	if err != nil {
		log.Fatal("BACKUP_BUCKET: ", err)
	}
	listKey, err := sign.ListKey(sign.Key(cfg.signMaster, "domains"))
	if err != nil {
		log.Fatal("SIGN_MASTER_KEY gives no key to sign the domain list with, make another one: ", err)
	}
	return &domains.Handler{
		Store: &domains.Store{DB: db}, Now: time.Now, Key: listKey, Bucket: bucket,
		DriveHosts: split(hostEnv("DRIVE_HOSTS")), FindHosts: split(hostEnv("FIND_HOSTS")), Mails: split(mustEnv("HELP_MAILS")),
		Backups: [2]string{"https://" + cfg.backupHosts[0] + "/list", bucketURL + "/list"},
	}
}

// newServer wires every route. A route not registered here for its Host answers 404 (rule 26 whitelist).
func newServer(db *sql.DB, cfg config, posts *post.Store, now func() time.Time) http.Handler {
	userStore := &user.Store{DB: db}
	urls := media.StaticURLs{Host: cfg.domains.StaticHost, ContentKey: cfg.contentKey}
	authFails := httpx.NewLimiter(30, time.Minute, now) // every 401 of an IP, users and back offices alike
	users := &user.Handler{
		Store:       userStore,
		Now:         now,
		DiscoverKey: sign.Key(cfg.signMaster, "discover"),
		AuthFails:   authFails,
		Creates:     httpx.NewLimiter(200, time.Minute, now),
	}
	logins := &staff.Handler{
		Store:      &staff.Store{DB: db},
		Now:        now,
		SecretKey:  sign.Key(cfg.signMaster, "totp"),
		AuthFails:  authFails,
		LoginFails: httpx.NewLimiter(5, 10*time.Minute, now),
		CodeFails:  httpx.NewLimiter(5, 10*time.Minute, now),
	}
	verdicts := &review.Store{DB: db}
	feed := &discover.Store{DB: db}
	kols := &kol.Handler{
		Store:     &kol.Store{DB: db},
		Posts:     posts,
		Now:       now,
		URLs:      urls,
		UploadURL: "https://upload." + cfg.backendHost + "/files/",
		UploadKey: sign.Key(cfg.signMaster, "upload"),
		FindHost:  cfg.domains.FindHost,
	}
	reviews := &review.Handler{
		Store:    verdicts,
		Posts:    posts,
		Feed:     feed,
		Now:      now,
		URLs:     urls,
		FindHost: cfg.domains.FindHost,
	}
	kolHost, reviewHost, adminHost := "kol."+cfg.backendHost, "review."+cfg.backendHost, "admin."+cfg.backendHost
	admins := &admin.Handler{
		Store:     &admin.Store{DB: db},
		Now:       now,
		URLs:      urls,
		Kols:      kols,
		Stats:     verdicts,
		Domains:   cfg.domains,
		KolURL:    "https://" + kolHost,
		ReviewURL: "https://" + reviewHost,
	}
	drives := &drive.Handler{
		Store:        &drive.Store{DB: db},
		Users:        userStore,
		Now:          now,
		URLs:         urls,
		VideoHost:    cfg.domains.VideoHost,
		VideoAuthKey: cfg.videoAuthKey,
		M3u8Key:      sign.Key(cfg.signMaster, "m3u8"),
		KeyKey:       sign.Key(cfg.signMaster, "key"),
		ContentKey:   cfg.contentKey,
	}
	discovers := &discover.Handler{
		Store:       feed,
		Users:       userStore,
		Now:         now,
		URLs:        urls,
		DiscoverKey: sign.Key(cfg.signMaster, "discover"),
		AuthFails:   authFails,
	}
	mux := http.NewServeMux()
	// Every drive and find in the lists answers alike, current or not: during a switch people are on both.
	for _, driveHost := range cfg.domains.DriveHosts {
		driveRoutes(mux, driveHost, users, drives, cfg.domains)
	}
	for _, findHost := range cfg.domains.FindHosts {
		findRoutes(mux, findHost, discovers)
	}
	kolRoutes(office(mux, logins, staff.KolOffice, kolHost+"/api/v1/kol"), kols, drives)
	reviewRoutes(office(mux, logins, staff.ReviewOffice, reviewHost+"/api/v1/review"), reviews, drives)
	adminRoutes(office(mux, logins, staff.AdminOffice, adminHost+"/api/v1/admin"), admins)
	for _, backupHost := range cfg.backupHosts {
		mux.HandleFunc("GET "+backupHost+"/list", cfg.domains.List)
	}
	mux.HandleFunc("/", httpx.NotFound)
	return httpx.Log(httpx.CanonicalPath(mux))
}

func driveRoutes(mux *http.ServeMux, driveHost string, users *user.Handler, drives *drive.Handler, d *domains.Handler) {
	// authed is a drive-domain endpoint behind Origin check, auth and ban check, in the contract's order.
	authed := func(h http.HandlerFunc) http.Handler { return httpx.CheckOrigin(users.Auth(h)) }
	mux.Handle("POST "+driveHost+"/api/v1/users", httpx.CheckOrigin(http.HandlerFunc(users.CreateUser)))
	mux.Handle("POST "+driveHost+"/api/v1/sessions", httpx.CheckOrigin(http.HandlerFunc(users.CreateSession)))
	mux.Handle("GET "+driveHost+"/api/v1/me", authed(users.GetMe))
	mux.Handle("POST "+driveHost+"/api/v1/saves", authed(drives.CreateSave))
	mux.Handle("GET "+driveHost+"/api/v1/saves", authed(drives.ListSaves))
	mux.Handle("DELETE "+driveHost+"/api/v1/saves/{folder_id}", authed(drives.DeleteSave))
	mux.Handle("GET "+driveHost+"/api/v1/saves/{folder_id}/videos", authed(drives.OpenSave))
	mux.Handle("GET "+driveHost+"/api/v1/purchases", authed(drives.ListPurchases))
	mux.Handle("GET "+driveHost+"/api/v1/purchases/{folder_id}/videos", authed(drives.OpenPurchase))
	mux.Handle("PUT "+driveHost+"/api/v1/saves/{folder_id}/pin", authed(drives.PinSave))
	mux.Handle("DELETE "+driveHost+"/api/v1/saves/{folder_id}/pin", authed(drives.PinSave))
	mux.Handle("PUT "+driveHost+"/api/v1/purchases/{folder_id}/pin", authed(drives.PinPurchase))
	mux.Handle("DELETE "+driveHost+"/api/v1/purchases/{folder_id}/pin", authed(drives.PinPurchase))
	mux.Handle("PUT "+driveHost+"/api/v1/purchases/kols/{kol_id}/pin", authed(drives.PinKol))
	mux.Handle("DELETE "+driveHost+"/api/v1/purchases/kols/{kol_id}/pin", authed(drives.PinKol))
	mux.Handle("GET "+driveHost+"/api/v1/folders/{folder_id}", authed(drives.GetFolder))
	mux.Handle("GET "+driveHost+"/api/v1/videos/{video_id}/play", httpx.NoStore(authed(drives.Play)))
	// No Origin check on /hls/: any player may fetch it, the URL signature is the auth.
	mux.Handle("GET "+driveHost+"/api/v1/hls/{name}", httpx.NoStore(http.HandlerFunc(drives.HLS)))
	// Nor on /domains: phones ask a new drive domain from the page of an old one.
	mux.HandleFunc("GET "+driveHost+"/api/v1/domains", d.Domains)
}

// handleFunc registers an endpoint of a back office under its prefix.
type handleFunc func(method, path string, h http.HandlerFunc)

// office registers the login of a back office and returns what registers the rest, behind that login. Each office (page
// and API) has its own domain, so its localStorage is out of reach of the user shell on the drive host and of the other
// offices. No answer may be kept: some hold a temporary password or the secret of a phone, and a verdict must be given
// on what is there now.
func office(mux *http.ServeMux, logins *staff.Handler, o staff.Office, prefix string) handleFunc {
	handle := func(method, path string, h http.Handler) {
		mux.Handle(method+" "+prefix+path, httpx.NoStore(httpx.CheckOrigin(h)))
	}
	handle("POST", "/login", logins.Login(o))
	handle("POST", "/login/password", logins.Password(o))
	handle("POST", "/login/code", logins.Code(o))
	return func(method, path string, h http.HandlerFunc) { handle(method, path, logins.Auth(o, h)) }
}

func kolRoutes(handle handleFunc, kols *kol.Handler, drives *drive.Handler) {
	handle("GET", "/me", kols.GetMe)
	handle("PATCH", "/me", kols.PatchMe)
	handle("POST", "/me/avatar-upload", kols.AvatarUpload)
	handle("GET", "/posts", kols.ListPosts)
	handle("GET", "/posts/counts", kols.CountPosts)
	handle("POST", "/posts", kols.CreatePost)
	handle("GET", "/posts/{id}", kols.GetPost)
	handle("PUT", "/posts/{id}", kols.SavePost)
	handle("PATCH", "/posts/{id}", kols.ChangeFolder)
	handle("POST", "/posts/{id}/cover-upload", kols.FolderCoverUpload)
	handle("DELETE", "/posts/{id}", kols.DeletePost)
	handle("DELETE", "/posts/{id}/draft", kols.DropDraft)
	handle("PUT", "/posts/{id}/sent", kols.SendPost)
	handle("PUT", "/posts/{id}/hidden", kols.SetHidden)
	handle("PUT", "/posts/{id}/pinned", kols.SetPinned)
	handle("GET", "/posts/{id}/videos", kols.ListVideos)
	handle("POST", "/posts/{id}/videos", kols.CreateVideo)
	handle("PUT", "/posts/{id}/video-order", kols.SetVideoOrder)
	handle("GET", "/paid", kols.ListPaid)
	handle("PUT", "/paid-order", kols.SetPaidOrder)
	handle("PATCH", "/videos/{id}", kols.RenameVideo)
	handle("DELETE", "/videos/{id}", kols.DeleteVideo)
	handle("POST", "/videos/{id}/cover-upload", kols.CoverUpload)
	handle("GET", "/hls/{name}", drives.OfficeHLS(staff.ID))
}

func reviewRoutes(handle handleFunc, reviews *review.Handler, drives *drive.Handler) {
	handle("GET", "/queue", reviews.Queue)
	handle("GET", "/queue/{id}", reviews.QueueItem)
	handle("PUT", "/queue/{id}", reviews.Judge)
	handle("GET", "/posts/{id}", reviews.Post)
	handle("PUT", "/posts/{id}/grade", reviews.Regrade)
	handle("PUT", "/posts/{id}/down", reviews.SetDown)
	handle("PUT", "/videos/{id}/verdict", reviews.JudgeVideo)
	handle("GET", "/verdicts", reviews.History)
	handle("POST", "/verdicts/{id}/undo", reviews.Undo)
	handle("GET", "/live", reviews.Live)
	handle("GET", "/hls/{name}", drives.OfficeHLS(func(*http.Request) uint64 { return 0 })) // of any KOL
}

func adminRoutes(handle handleFunc, admins *admin.Handler) {
	handle("GET", "/kols", admins.ListKols)
	handle("POST", "/kols", admins.CreateKol)
	handle("GET", "/kols/{id}", admins.GetKol)
	handle("PATCH", "/kols/{id}", admins.PatchKol)
	handle("POST", "/kols/{id}/avatar-upload", admins.AvatarUpload)
	handle("GET", "/kols/{id}/stats", admins.KolStats)
	handle("POST", "/kols/{id}/reset", admins.ResetKol)
	handle("PUT", "/kols/{id}/stopped", admins.StopKol)
	handle("GET", "/reviewers", admins.ListReviewers)
	handle("POST", "/reviewers", admins.CreateReviewer)
	handle("POST", "/reviewers/{id}/reset", admins.ResetReviewer)
	handle("PUT", "/reviewers/{id}/stopped", admins.StopReviewer)
	handle("GET", "/stats", admins.AllStats)
	handle("GET", "/domains", admins.GetDomains)
	handle("PUT", "/domains/{key}", admins.SetDomain)
	handle("GET", "/log", admins.Log)
}

// The find domain is same-origin with its iframe page: no Origin check and no CORS (contract).
func findRoutes(mux *http.ServeMux, findHost string, discovers *discover.Handler) {
	mux.HandleFunc("GET "+findHost+"/api/v1/feed", discovers.Feed)
	mux.HandleFunc("GET "+findHost+"/api/v1/follows", discovers.ListFollows)
	mux.HandleFunc("GET "+findHost+"/api/v1/kols/{kol_id}", discovers.GetKol)
	mux.HandleFunc("PUT "+findHost+"/api/v1/kols/{kol_id}/follow", discovers.Follow)
	mux.HandleFunc("DELETE "+findHost+"/api/v1/kols/{kol_id}/follow", discovers.Unfollow)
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
