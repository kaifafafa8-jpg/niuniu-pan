// Command admin is the operator CLI (contract D4). It runs on the server and is never exposed over HTTP.
//
//	admin kol create --account A --name N [--fans-base 0]   (password on stdin)
//	admin kol set --id ID [--password] [--fans-base N]      (--password reads the new one from stdin)
//	admin user extend --id ID --days N
//	admin user set-expiry --id ID --at 2026-12-31T00:00:00Z
//	admin user ban --id ID
//	admin user unban --id ID
//	admin user reset-recovery --id ID
//	admin domain show
//	admin domain set [--drive H] [--find H] [--static H] [--video H] [--mail M] [--no-check]
//
// Pipe the password in so it never appears in shell history or ps: read -rs P; printf %s "$P" | admin ...
package main

import (
	"bufio"
	"context"
	"database/sql"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/go-sql-driver/mysql"

	"github.com/kaifafafa8-jpg/niuniu-pan/internal/domains"
	"github.com/kaifafafa8-jpg/niuniu-pan/internal/kol"
	"github.com/kaifafafa8-jpg/niuniu-pan/internal/user"
)

func main() {
	db, err := openDB(os.Getenv("MYSQL_DSN"))
	if err == nil {
		err = run(context.Background(), os.Args[1:], os.Stdin, os.Stdout, db, time.Now)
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

var errUsage = errors.New("usage: admin kol create|set, admin user extend|set-expiry|ban|unban|reset-recovery, admin domain show|set (see source header)")

func run(ctx context.Context, args []string, stdin io.Reader, stdout io.Writer, db *sql.DB, now func() time.Time) error {
	if len(args) < 2 {
		return errUsage
	}
	fs := flag.NewFlagSet(args[0]+" "+args[1], flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	id := new(uint64)
	if args[0] != "domain" && args[0]+" "+args[1] != "kol create" {
		fs.Uint64Var(id, "id", 0, "")
	}
	switch args[0] + " " + args[1] {
	case "kol create":
		account := fs.String("account", "", "")
		name := fs.String("name", "", "")
		fansBase := fs.Uint("fans-base", 0, "")
		if err := parse(fs, args[2:], nil); err != nil {
			return err
		}
		return kolCreate(ctx, &kol.Store{DB: db}, stdin, stdout, *account, *name, *fansBase, now())
	case "kol set":
		password := fs.Bool("password", false, "")
		fansBase := fs.Uint("fans-base", 0, "")
		if err := parse(fs, args[2:], id); err != nil {
			return err
		}
		return kolSet(ctx, &kol.Store{DB: db}, stdin, stdout, *id, *password, flagSet(fs, "fans-base"), *fansBase)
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
		store := &domains.Store{DB: db}
		cur, err := store.Get(ctx)
		if err != nil {
			return err
		}
		next := domains.Row{}
		if cur != nil {
			next = *cur
		}
		fs.StringVar(&next.Drive, "drive", next.Drive, "")
		fs.StringVar(&next.Find, "find", next.Find, "")
		fs.StringVar(&next.Static, "static", next.Static, "")
		fs.StringVar(&next.Video, "video", next.Video, "")
		fs.StringVar(&next.Mail, "mail", next.Mail, "")
		noCheck := fs.Bool("no-check", false, "")
		if err := parse(fs, args[2:], nil); err != nil {
			return err
		}
		if fs.NFlag() == 0 {
			return errors.New("nothing to set: give at least one of --drive, --find, --static, --video, --mail, --no-check")
		}
		return report(stdout, domainSet(ctx, store, cur, next, *noCheck), "written; the API service takes it over within 10 seconds, admin domain show tells")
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

func flagSet(fs *flag.FlagSet, name string) bool {
	set := false
	fs.Visit(func(f *flag.Flag) { set = set || f.Name == name })
	return set
}

func report(stdout io.Writer, err error, ok string) error {
	if err == nil {
		fmt.Fprintln(stdout, ok)
	}
	return err
}

func kolCreate(ctx context.Context, s *kol.Store, stdin io.Reader, stdout io.Writer, account, name string, fansBase uint, now time.Time) error {
	account, name = strings.TrimSpace(account), strings.TrimSpace(name)
	if account == "" || utf8.RuneCountInString(account) > 64 {
		return errors.New("--account must be 1-64 characters")
	}
	if name == "" || utf8.RuneCountInString(name) > 32 {
		return errors.New("--name must be 1-32 characters")
	}
	fans, err := fansBaseValue(fansBase)
	if err != nil {
		return err
	}
	hash, err := readPassword(stdin)
	if err != nil {
		return err
	}
	id, err := s.Create(ctx, account, name, hash, fans, now)
	return report(stdout, err, fmt.Sprintf("kol created, id %d", id))
}

// kolSet applies --password then --fans-base as two statements; each prints when it succeeds,
// so a failure of the second still shows that the first took effect.
func kolSet(ctx context.Context, s *kol.Store, stdin io.Reader, stdout io.Writer, id uint64, password, setFans bool, fansBase uint) error {
	if !password && !setFans {
		return errors.New("nothing to set: give --password and/or --fans-base")
	}
	if password {
		hash, err := readPassword(stdin)
		if err == nil {
			err = s.SetPassword(ctx, id, hash)
		}
		if err := report(stdout, err, "password reset, current login ended"); err != nil {
			return err
		}
	}
	if setFans {
		fans, err := fansBaseValue(fansBase)
		if err == nil {
			err = s.SetFansBase(ctx, id, fans)
		}
		return report(stdout, err, "fans_base set")
	}
	return nil
}

func fansBaseValue(v uint) (uint32, error) {
	if v > 1<<32-1 {
		return 0, errors.New("--fans-base is too large")
	}
	return uint32(v), nil
}

// minPassword is the shortest KOL password (contract v1.2): the KOL back office faces the internet.
const minPassword = 12

// readPassword takes the first line of stdin, without its line ending, checks its length and bcrypts it.
func readPassword(stdin io.Reader) (string, error) {
	line, err := bufio.NewReader(stdin).ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return "", err
	}
	pw := strings.TrimRight(line, "\r\n")
	if pw == "" {
		return "", errors.New("password must be given on stdin")
	}
	if utf8.RuneCountInString(pw) < minPassword {
		return "", fmt.Errorf("password must be at least %d characters", minPassword)
	}
	return kol.HashPassword(pw)
}
