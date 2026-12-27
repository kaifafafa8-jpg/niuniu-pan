package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/kaifafafa8-jpg/niuniu-pan/internal/domains"
)

// client does not follow redirects: the address itself must be the one that answers.
var client = &http.Client{
	Timeout:       10 * time.Second,
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

func get(ctx context.Context, url string) (int, []byte, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		return 0, nil, err
	}
	res, err := client.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer res.Body.Close()
	body, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	return res.StatusCode, body, err
}

// answer is what GET /api/v1/domains gives.
type answer struct{ List, Key, Find string }

func askDrive(ctx context.Context, host string) (a answer, err error) {
	code, body, err := get(ctx, "https://"+host+"/api/v1/domains")
	if err == nil && code != http.StatusOK {
		err = fmt.Errorf("answers %d", code)
	}
	if err == nil {
		err = json.Unmarshal(body, &a)
	}
	return a, err
}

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
	a, err := askDrive(ctx, row.Drive)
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
		_, body, err := get(ctx, backup)
		report(backup, string(body), err)
	}
	if !same {
		return errors.New("what is served is not what the table says: wait 10 seconds after a change, then look for ALERT in the API service's log")
	}
	return nil
}

// domainSet writes what the flags name over the row in the table; the first run, which has none, needs them all and has
// nothing to check against yet. Every domain that changes must answer first, or nothing is written.
func domainSet(ctx context.Context, s *domains.Store, fs *flag.FlagSet, args []string) error {
	cur, err := s.Get(ctx)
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
	if err := checkRow(&next); err != nil {
		return err
	}
	if cur != nil {
		next = changes(*cur, next)
		if !*noCheck {
			if err := checkDomains(ctx, cur.List, next); err != nil {
				return fmt.Errorf("nothing was changed: %w", err)
			}
		}
	}
	return s.Set(ctx, next, *noCheck)
}

// checkRow puts the domains in lower case, as browsers send them, and refuses what is no domain or no address.
func checkRow(r *domains.Row) error {
	for _, d := range []struct {
		flag string
		host *string
	}{{"--drive", &r.Drive}, {"--find", &r.Find}, {"--static", &r.Static}, {"--video", &r.Video}} {
		if *d.host = strings.ToLower(*d.host); !bareHost.MatchString(*d.host) {
			return fmt.Errorf("%s must be a bare domain, without https://, port, path or a dot at the end", d.flag)
		}
	}
	if r.Mail == "" || strings.ContainsAny(r.Mail, " \t\r\n") {
		return errors.New("--mail must be an address without spaces")
	}
	return nil
}

// changes empties in next what is the same in cur. It is not this command's to write: while it asks the new domains,
// another one may change the rest.
func changes(cur, next domains.Row) domains.Row {
	for _, f := range [][2]*string{{&cur.Drive, &next.Drive}, {&cur.Find, &next.Find}, {&cur.Static, &next.Static}, {&cur.Video, &next.Video}, {&cur.Mail, &next.Mail}} {
		if *f[0] == *f[1] {
			*f[1] = ""
		}
	}
	return next
}

var bareHost = regexp.MustCompile(`^[a-z0-9-]+(\.[a-z0-9-]+)+$`)

// checkDomains tells whether the server's side of each new domain is ready; whether the mainland can reach it, it
// cannot know. list is the one in the table.
func checkDomains(ctx context.Context, list string, next domains.Row) error {
	if next.Drive != "" {
		// Any site can answer 200. Only this API service has the very list that is in the table.
		if a, err := askDrive(ctx, next.Drive); err != nil {
			return fmt.Errorf("drive %s: %w", next.Drive, err)
		} else if list == "" || a.List != list {
			return fmt.Errorf("drive %s does not serve the list in the table, so it is not this API service", next.Drive)
		}
	}
	if next.Find != "" {
		if code, _, err := get(ctx, "https://"+next.Find+"/api/v1/feed"); err != nil {
			return fmt.Errorf("find %s: %w", next.Find, err)
		} else if code != http.StatusOK {
			return fmt.Errorf("find %s answers %d", next.Find, code)
		}
	}
	for _, cdn := range []string{next.Static, next.Video} {
		if cdn != "" {
			if _, _, err := get(ctx, "https://"+cdn+"/"); err != nil { // any answer means a good certificate
				return err
			}
		}
	}
	return nil
}
