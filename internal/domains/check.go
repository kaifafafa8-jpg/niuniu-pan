package domains

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"
)

// client does not follow redirects: the address itself must be the one that answers.
var client = &http.Client{
	Timeout:       10 * time.Second,
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

// Fetch is a GET that answers with the status and at most 1MB of the body.
func Fetch(ctx context.Context, url string) (int, []byte, error) {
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

// Answer is what GET /api/v1/domains gives.
type Answer struct{ List, Key, Find string }

func AskDrive(ctx context.Context, host string) (a Answer, err error) {
	code, body, err := Fetch(ctx, "https://"+host+"/api/v1/domains")
	if err == nil && code != http.StatusOK {
		err = fmt.Errorf("answers %d", code)
	}
	if err == nil {
		err = json.Unmarshal(body, &a)
	}
	return a, err
}

// Clean puts the domains in lower case, as browsers send them, and refuses what is no domain or no address.
func (r *Row) Clean() error {
	for _, d := range []struct {
		name string
		host *string
	}{{"drive", &r.Drive}, {"find", &r.Find}, {"static", &r.Static}, {"video", &r.Video}} {
		if *d.host = strings.ToLower(*d.host); !bareHost.MatchString(*d.host) {
			return fmt.Errorf("%s must be a bare domain, without https://, port, path or a dot at the end", d.name)
		}
	}
	if r.Mail == "" || strings.ContainsAny(r.Mail, " \t\r\n") {
		return errors.New("mail must be an address without spaces")
	}
	return nil
}

// Changes empties in next what is the same in cur. That is not the caller's to write: while it asks the new domains,
// somebody else may change the rest.
func Changes(cur, next Row) Row {
	for _, f := range [][2]*string{{&cur.Drive, &next.Drive}, {&cur.Find, &next.Find}, {&cur.Static, &next.Static}, {&cur.Video, &next.Video}, {&cur.Mail, &next.Mail}} {
		if *f[0] == *f[1] {
			*f[1] = ""
		}
	}
	return next
}

// Said is what a change written by Set reads like in the log; r is what Changes left of it. Empty when it left nothing.
func (r Row) Said() string {
	var parts []string
	for _, f := range [][2]string{{"网盘", r.Drive}, {"发现", r.Find}, {"图片", r.Static}, {"播放", r.Video}, {"求助邮箱", r.Mail}} {
		if f[1] != "" {
			parts = append(parts, f[0]+"换成 "+f[1])
		}
	}
	if parts == nil {
		return ""
	}
	return "换域名：" + strings.Join(parts, "，")
}

var bareHost = regexp.MustCompile(`^[a-z0-9-]+(\.[a-z0-9-]+)+$`)

// Reach tells whether the server's side of each new domain is ready; whether the mainland can reach it, it
// cannot know. list is the one in the table.
func Reach(ctx context.Context, list string, next Row) error {
	if next.Drive != "" {
		// Any site can answer 200. Only this API service has the very list that is in the table.
		if a, err := AskDrive(ctx, next.Drive); err != nil {
			return fmt.Errorf("drive %s: %w", next.Drive, err)
		} else if list == "" || a.List != list {
			return fmt.Errorf("drive %s does not serve the list in the table, so it is not this API service", next.Drive)
		}
	}
	if next.Find != "" {
		if code, _, err := Fetch(ctx, "https://"+next.Find+"/api/v1/feed"); err != nil {
			return fmt.Errorf("find %s: %w", next.Find, err)
		} else if code != http.StatusOK {
			return fmt.Errorf("find %s answers %d", next.Find, code)
		}
	}
	for _, cdn := range []string{next.Static, next.Video} {
		if cdn != "" {
			if _, _, err := Fetch(ctx, "https://"+cdn+"/"); err != nil { // any answer means a good certificate
				return err
			}
		}
	}
	return nil
}
