// Command worker is the transcoder on upload.<domain2>: the tus upload entry, the video queue and the
// daily cleanup. It connects straight to the database; there is no internal API between it and the
// API service. It holds only the "upload" and "post-dir" signing sub-keys, never the master key
// (contract "签名").
package main

import (
	"context"
	"database/sql"
	"encoding/hex"
	"log"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	osuser "os/user"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/go-sql-driver/mysql"

	"github.com/kaifafafa8-jpg/niuniu-pan/internal/media"
	"github.com/kaifafafa8-jpg/niuniu-pan/internal/transcode"
)

const (
	// Nginx on the same machine terminates TLS for upload.<domain2> and proxies here (request buffering off).
	listenAddr = "127.0.0.1:8081"
	// dataDir is on the 500GB data disk.
	dataDir = "/data/niuniu"
	// sandboxUser runs ffmpeg, ffprobe and vips; it owns nothing and has no secrets.
	sandboxUser = "niuniu-sandbox"
)

func main() {
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, nil)))
	env := func(name string) string {
		v := os.Getenv(name)
		if v == "" {
			log.Fatal(name + " is required")
		}
		return v
	}
	uploadKey, err := hex.DecodeString(env("UPLOAD_SIGN_KEY"))
	if err != nil || len(uploadKey) != 32 {
		log.Fatal("UPLOAD_SIGN_KEY must be the 32-byte hex \"upload\" sub-key (see README)")
	}
	postDirKey, err := hex.DecodeString(env("POST_DIR_SIGN_KEY"))
	if err != nil || len(postDirKey) != 32 {
		log.Fatal("POST_DIR_SIGN_KEY must be the 32-byte hex \"post-dir\" sub-key (see README)")
	}
	contentKey, err := hex.DecodeString(env("CONTENT_MASTER_KEY"))
	if err != nil || len(contentKey) != 32 {
		log.Fatal("CONTENT_MASTER_KEY must be exactly 32 bytes, hex encoded")
	}
	videos, err := media.NewCOS(env("COS_VIDEO_BUCKET"), env("COS_SECRET_ID"), env("COS_SECRET_KEY"))
	if err != nil {
		log.Fatal("COS_VIDEO_BUCKET: ", err)
	}
	public, err := media.NewCOS(env("COS_PUBLIC_BUCKET"), env("COS_SECRET_ID"), env("COS_SECRET_KEY"))
	if err != nil {
		log.Fatal("COS_PUBLIC_BUCKET: ", err)
	}
	sandbox, err := sandboxCredential()
	if err != nil {
		log.Fatal("sandbox user ", sandboxUser, ": ", err)
	}
	db, err := openDB(env("MYSQL_DSN"))
	if err != nil {
		log.Fatal(err)
	}
	w := &transcode.Worker{
		DB: db, Videos: videos, Public: public, ContentKey: contentKey, UploadKey: uploadKey, PostDirKey: postDirKey,
		Dir: dataDir, Origin: "https://" + strings.ToLower(env("DRIVE_HOST")), Sandbox: sandbox,
		DeleteOrphans: os.Getenv("ORPHAN_DELETE") == "1", Now: time.Now,
	}
	if err := w.Init(); err != nil {
		log.Fatal(err)
	}
	h, err := w.UploadHandler()
	if err != nil {
		log.Fatal(err)
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer stop()
	go w.RunDaily(ctx)
	srv := &http.Server{Addr: listenAddr, Handler: h, ReadHeaderTimeout: 10 * time.Second}
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		<-ctx.Done()
		// Lets a finishing upload complete its move-and-queue step before the process exits.
		sctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		srv.Shutdown(sctx)
	}()
	go func() {
		if err := srv.ListenAndServe(); err != http.ErrServerClosed {
			log.Fatal(err)
		}
	}()
	w.RunQueue(ctx) // returns after ctx ends and running jobs have stopped
	<-stopped
}

func sandboxCredential() (*transcode.SandboxUser, error) {
	u, err := osuser.Lookup(sandboxUser)
	if err != nil {
		return nil, err
	}
	uid, err := strconv.ParseUint(u.Uid, 10, 32)
	if err != nil {
		return nil, err
	}
	gid, err := strconv.ParseUint(u.Gid, 10, 32)
	if err != nil {
		return nil, err
	}
	return &transcode.SandboxUser{UID: int(uid), GID: int(gid)}, nil
}

// openDB forces UTC like the API service. It does not migrate: only the API service does, and the
// transcoder's account has no DDL rights.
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
	return sql.Open("mysql", cfg.FormatDSN())
}
