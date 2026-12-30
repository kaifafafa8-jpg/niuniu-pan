// Command admin is the operator CLI (contract D4). It runs on the server and is never exposed over HTTP.
//
//	admin staff create --account A --name N       (an admin; reviewers and KOLs are made in the admin office)
//	admin staff reset --account A                 (an admin or a reviewer)
//	admin staff stop --account A
//	admin staff start --account A
//	admin user extend --id ID --days N
//	admin user set-expiry --id ID --at 2026-12-31T00:00:00Z
//	admin user give --id ID --post ID             (the folder of a paid post)
//	admin user ban --id ID
//	admin user unban --id ID
//	admin user reset-recovery --id ID
//	admin domain show
//	admin domain set [--drive H] [--find H] [--static H] [--video H] [--mail M] [--no-check]
package main

import (
	"context"
	"database/sql"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/go-sql-driver/mysql"

	"github.com/kaifafafa8-jpg/niuniu-pan/internal/domains"
	"github.com/kaifafafa8-jpg/niuniu-pan/internal/httpx"
	"github.com/kaifafafa8-jpg/niuniu-pan/internal/staff"
	"github.com/kaifafafa8-jpg/niuniu-pan/internal/user"
)

func main() {
	db, err := openDB(os.Getenv("MYSQL_DSN"))
	if err == nil {
		err = run(context.Background(), os.Args[1:], os.Stdout, db, time.Now)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

// openDB forces UTC like the API service. It does not migrate: only the API service does.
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

// maxDays keeps the expiry inside DATETIME; no real grant comes close.
const maxDays = 36500

var errUsage = errors.New("usage: admin staff create|reset|stop|start, admin user extend|set-expiry|give|ban|unban|reset-recovery, admin domain show|set (see source header)")

func run(ctx context.Context, args []string, stdout io.Writer, db *sql.DB, now func() time.Time) error {
	if len(args) < 2 {
		return errUsage
	}
	fs := flag.NewFlagSet(args[0]+" "+args[1], flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	id := new(uint64)
	if args[0] == "user" {
		fs.Uint64Var(id, "id", 0, "")
	}
	switch args[0] + " " + args[1] {
	case "staff create", "staff reset", "staff stop", "staff start":
		account, name := fs.String("account", "", ""), new(string)
		if args[1] == "create" {
			name = fs.String("name", "", "")
		}
		if err := parse(fs, args[2:], nil); err != nil {
			return err
		}
		return staffCommand(ctx, db, stdout, args[1], *account, *name, now().UTC().Truncate(time.Second))
	case "user extend":
		days := fs.Int("days", 0, "")
		if err := parse(fs, args[2:], id); err != nil {
			return err
		}
		if *days < 1 || *days > maxDays {
			return fmt.Errorf("--days must be 1-%d", maxDays)
		}
		return report(stdout, (&user.Store{DB: db}).Extend(ctx, *id, *days, now()), "extended")
	case "user set-expiry":
		at := fs.String("at", "", "")
		if err := parse(fs, args[2:], id); err != nil {
			return err
		}
		t, err := time.Parse(time.RFC3339, *at)
		if err != nil {
			return errors.New("--at must be RFC 3339, e.g. 2026-12-31T00:00:00Z")
		}
		return report(stdout, (&user.Store{DB: db}).SetExpiry(ctx, *id, t), "expiry set")
	case "user give":
		postID := fs.Uint64("post", 0, "")
		if err := parse(fs, args[2:], id); err != nil {
			return err
		}
		err := (&user.Store{DB: db}).Give(ctx, *id, *postID, now())
		if errors.Is(err, user.ErrHas) {
			return report(stdout, nil, "nothing changed: "+err.Error())
		}
		return report(stdout, err, "given")
	case "user ban", "user unban":
		if err := parse(fs, args[2:], id); err != nil {
			return err
		}
		return report(stdout, (&user.Store{DB: db}).SetBanned(ctx, *id, args[1] == "ban"), args[1]+"ned")
	case "user reset-recovery":
		if err := parse(fs, args[2:], id); err != nil {
			return err
		}
		code, err := (&user.Store{DB: db}).ResetRecovery(ctx, *id)
		return report(stdout, err, "new recovery code (shown once, all devices logged out): "+code)
	case "domain show":
		if err := parse(fs, args[2:], nil); err != nil {
			return err
		}
		return domainShow(ctx, &domains.Store{DB: db}, stdout)
	case "domain set":
		return report(stdout, domainSet(ctx, db, fs, args[2:], now().UTC().Truncate(time.Second)), "written; the API service takes it over within 10 seconds, admin domain show tells")
	}
	return errUsage
}

// parse rejects stray arguments and, when id is given, requires --id.
func parse(fs *flag.FlagSet, args []string, id *uint64) error {
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("unexpected argument %q", fs.Arg(0))
	}
	if id != nil && *id == 0 {
		return errors.New("--id is required")
	}
	return nil
}

func report(stdout io.Writer, err error, ok string) error {
	if err == nil {
		fmt.Fprintln(stdout, ok)
	}
	return err
}

// staffCommand is the only way to the first admin and to the accounts of admins.
func staffCommand(ctx context.Context, db *sql.DB, stdout io.Writer, command, account, name string, now time.Time) error {
	if command == "create" && !staff.ValidAccount(account) {
		return errors.New("--account must be 3-32 characters of a-z, 0-9 and _")
	}
	if command == "create" {
		var err error
		if name, err = httpx.Text(name, "name", 1, 32); err != nil {
			return errors.New("--name must be 1-32 characters")
		}
	}
	said := "stopped, its login ended"
	err := staff.Write(ctx, db, 0, now, func(tx *sql.Tx) (string, error) {
		if command == "create" {
			password, err := staff.CreateStaff(ctx, tx, account, name, true, now)
			said = "admin created, temporary password (shown once): " + password
			return "创建管理员 " + name + "（" + account + "）", err
		}
		var id uint64
		err := tx.QueryRowContext(ctx, `SELECT id FROM staff WHERE account = ?`, account).Scan(&id)
		if errors.Is(err, sql.ErrNoRows) {
			err = staff.ErrNotFound
		}
		if err != nil {
			return "", err
		}
		if command == "reset" {
			_, name, password, err := staff.Reset(ctx, tx, staff.Everyone, id)
			said = "reset, temporary password (shown once): " + password
			return "重置 " + name + " 的密码和二步验证", err
		}
		name, err := staff.SetStopped(ctx, tx, staff.Everyone, id, command == "stop")
		if command == "start" {
			said = "started"
			return "恢复 " + name, err
		}
		return "停用 " + name, err
	})
	return report(stdout, err, said)
}
