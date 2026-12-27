package main

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/kaifafafa8-jpg/niuniu-pan/internal/domains"
	"github.com/kaifafafa8-jpg/niuniu-pan/internal/staff"
)

// domainShow prints the table and compares it with what phones are told. It fails while they differ: the API service
// has not taken the change over yet, or refuses to (its log says why, with ALERT).
func domainShow(ctx context.Context, s *domains.Store, stdout io.Writer) error {
	row, err := s.Get(ctx)
	if err != nil {
		return err
	}
	if row == nil {
		return errors.New("the domains table has no row yet: run admin domain set")
	}
	fmt.Fprintf(stdout, "table\n  drive   %s\n  find    %s\n  static  %s\n  video   %s\n  mail    %s\n", row.Drive, row.Find, row.Static, row.Video, row.Mail)
	var list domains.List
	body, _, _ := strings.Cut(row.List, ".")
	if raw, err := base64.RawURLEncoding.DecodeString(body); err != nil || json.Unmarshal(raw, &list) != nil {
		return errors.New("the table holds no signed list: the API service signs one within 10 seconds, or its log says why not")
	}
	fmt.Fprintf(stdout, "list\n  version %d (%s)\n  drive   %s\n  mail    %s\n  backup  %s\n  backup  %s\n",
		list.V, time.Unix(list.V, 0).UTC().Format(time.RFC3339), list.Drive, list.Mail, list.Backups[0], list.Backups[1])

	same := list.Drive == "https://"+row.Drive && list.Mail == row.Mail
	a, err := domains.AskDrive(ctx, row.Drive)
	fmt.Fprintf(stdout, "served\n  key     %s\n  find    %s\n", a.Key, a.Find)
	same = same && a.Find == "https://"+row.Find
	report := func(place, got string, err error) {
		state := "same list as the table"
		if err != nil {
			state = "FAILED: " + err.Error()
		} else if got != row.List {
			state = "ANOTHER LIST"
		}
		same = same && err == nil && got == row.List
		fmt.Fprintf(stdout, "  %s: %s\n", place, state)
	}
	report("https://"+row.Drive, a.List, err)
	for _, backup := range list.Backups {
		_, body, err := domains.Fetch(ctx, backup)
		report(backup, string(body), err)
	}
	if !same {
		return errors.New("what is served is not what the table says: wait 10 seconds after a change, then look for ALERT in the API service's log")
	}
	return nil
}

// domainSet writes what the flags name over the row in the table; the first run, which has none, needs them all and has
// nothing to check against yet. Every domain that changes must answer first, or nothing is written.
func domainSet(ctx context.Context, db *sql.DB, fs *flag.FlagSet, args []string, now time.Time) error {
	cur, err := (&domains.Store{DB: db}).Get(ctx)
	if err != nil {
		return err
	}
	var next domains.Row
	if cur != nil {
		next = *cur
	}
	fs.StringVar(&next.Drive, "drive", next.Drive, "")
	fs.StringVar(&next.Find, "find", next.Find, "")
	fs.StringVar(&next.Static, "static", next.Static, "")
	fs.StringVar(&next.Video, "video", next.Video, "")
	fs.StringVar(&next.Mail, "mail", next.Mail, "")
	noCheck := fs.Bool("no-check", false, "")
	if err := parse(fs, args, nil); err != nil {
		return err
	}
	if fs.NFlag() == 0 {
		return errors.New("nothing to set: give at least one of --drive, --find, --static, --video, --mail, --no-check")
	}
	if err := next.Clean(); err != nil {
		return fmt.Errorf("--%w", err)
	}
	if cur != nil {
		next = domains.Changes(*cur, next)
	}
	what := next.Said()
	switch {
	case *noCheck:
		what = cmp.Or(what, "换域名") + "（没有检查，清单重新签）"
	case what == "":
		return errors.New("nothing was changed: the table has these values already")
	case cur != nil:
		if err := domains.Reach(ctx, cur.List, next); err != nil {
			return fmt.Errorf("nothing was changed: %w", err)
		}
	}
	return staff.Write(ctx, db, 0, now, func(tx *sql.Tx) (string, error) {
		return what, domains.Set(ctx, tx, next, *noCheck)
	})
}
