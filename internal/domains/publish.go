package domains

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/kaifafafa8-jpg/niuniu-pan/internal/sign"
)

// List is what a phone needs to find the drive domain again; what is sent is its JSON with a signature.
// Phones in the field know only these fields: add to them, never change one.
type List struct {
	V       int64     `json:"v"`
	Drive   string    `json:"drive"`
	Backups [2]string `json:"backups"`
	Mail    string    `json:"mail"`
}

// Poll takes up what "admin domain set" wrote, within 10 seconds: that is another process, with no way to tell
// this one.
func (h *Handler) Poll(ctx context.Context) {
	tick := time.Tick(10 * time.Second)
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick:
			h.poll(ctx)
		}
	}
}

func (h *Handler) poll(ctx context.Context) {
	if err := h.Refresh(ctx); err != nil {
		slog.Error("ALERT domains not taken over, the previous ones stay in use", "err", err)
	}
}

// Refresh reads the row and makes it the one in use, with a newly signed list if one is due. After an error
// everything is as before.
func (h *Handler) Refresh(ctx context.Context) error {
	// A connection that hangs must not end the polling for good.
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	row, err := h.Store.Get(ctx)
	if err != nil {
		return err
	}
	signed, err := h.check(row)
	if err != nil {
		return err
	}
	// Time, not a count: after a restore from backup a count would fall behind what phones already hold.
	h.version = max(h.version, signed.V)
	next := List{V: max(h.Now().Unix(), h.version+1), Drive: "https://" + row.Drive, Backups: h.Backups, Mail: row.Mail}
	if signed.V = next.V; signed != next {
		raw, err := json.Marshal(next)
		if err != nil {
			return err
		}
		if row.List, err = sign.SignList(h.Key, raw); err != nil {
			return err
		}
		if err := h.Store.setList(ctx, row.List); err != nil {
			return err
		}
		h.version = next.V
	}
	h.adopt(row)
	return nil
}

// check returns the list in the row, empty if there is none. It stands between someone who can write to the
// database and every phone: a list we sign for a domain of theirs, or one of their own with a version so high that
// no later one counts, would take all recovery codes along.
func (h *Handler) check(row *Row) (List, error) {
	var l List
	switch {
	case row == nil:
		return l, errors.New("the domains table has no row: run admin domain set, then start again")
	case !slices.Contains(h.DriveHosts, row.Drive):
		return l, fmt.Errorf("drive %q is not in DRIVE_HOSTS", row.Drive)
	case !slices.Contains(h.FindHosts, row.Find):
		return l, fmt.Errorf("find %q is not in FIND_HOSTS", row.Find)
	case !slices.Contains(h.Mails, row.Mail):
		return l, fmt.Errorf("mail %q is not in HELP_MAILS", row.Mail)
	case row.List == "":
		return l, nil
	}
	raw, err := sign.OpenList(&h.Key.PublicKey, row.List)
	if err != nil {
		return l, fmt.Errorf("%w: is SIGN_MASTER_KEY the one kept offline? If it is, somebody changed the table", err)
	}
	err = json.Unmarshal(raw, &l)
	return l, err
}

func (h *Handler) adopt(row *Row) {
	switch old := h.current.Swap(row); {
	case old == nil:
		h.changed = make(chan struct{}, 1) // Publish begins with this list anyway
	case old.List != row.List:
		select {
		case h.changed <- struct{}{}:
		default:
		}
	}
}

// Publish keeps the list in the backup bucket: at the start, after every change, and once an hour. It is apart from
// Poll because a bucket that hangs must not hold up a switch.
func (h *Handler) Publish(ctx context.Context) {
	var last string // what the bucket took; due again only when the hour is over
	for {
		list, wait := h.current.Load().List, time.Hour
		if list == last {
			h.compare(ctx, list)
		}
		if err := h.upload(ctx, list); err != nil {
			slog.Error("ALERT the domain list is not in the backup bucket, trying again in 10 seconds", "err", err)
			list, wait = "", 10*time.Second
		}
		last = list
		select {
		case <-ctx.Done():
			return
		case <-h.changed:
		case <-time.After(wait):
		}
	}
}

const bucketTimeout = 10 * time.Second

func (h *Handler) upload(ctx context.Context, list string) error {
	ctx, cancel := context.WithTimeout(ctx, bucketTimeout)
	defer cancel()
	return h.Bucket.Put(ctx, "list", strings.NewReader(list), "text/plain; charset=utf-8")
}

// compare reports a list that somebody deleted or replaced: nothing else would ever show it. A read that fails says
// nothing about that.
func (h *Handler) compare(ctx context.Context, list string) {
	ctx, cancel := context.WithTimeout(ctx, bucketTimeout)
	defer cancel()
	if got, err := h.Bucket.Read(ctx, "list"); err == nil && string(got) != list {
		slog.Error("ALERT 备份桶被改过 (someone else wrote to the backup bucket): the COS keys are out, replace them")
	}
}
