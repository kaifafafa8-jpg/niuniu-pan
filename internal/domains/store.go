package domains

import (
	"context"
	"database/sql"
	"errors"
)

type Store struct{ DB *sql.DB }

// Row is the one row of the domains table: the hosts in use (without https://), the help mailbox and the signed
// list, which is empty when it has not been signed yet or is to be signed again.
type Row struct {
	Drive, Find, Static, Video, Mail, List string
}

// Get returns nil when the row has not been made yet.
func (s *Store) Get(ctx context.Context) (*Row, error) {
	var r Row
	err := s.DB.QueryRowContext(ctx, `SELECT drive_host, find_host, static_host, video_host, mail, list FROM domains WHERE id = 1`).
		Scan(&r.Drive, &r.Find, &r.Static, &r.Video, &r.Mail, &r.List)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &r, nil
}

// Set writes the hosts and the mailbox that r has; an empty one stays as it is. The list it leaves alone or clears,
// because only the API service can sign.
func (s *Store) Set(ctx context.Context, r Row, clearList bool) error {
	_, err := s.DB.ExecContext(ctx, `INSERT INTO domains (id, drive_host, find_host, static_host, video_host, mail)
		VALUES (1, ?, ?, ?, ?, ?) AS new
		ON DUPLICATE KEY UPDATE drive_host = IF(new.drive_host = '', domains.drive_host, new.drive_host),
			find_host = IF(new.find_host = '', domains.find_host, new.find_host),
			static_host = IF(new.static_host = '', domains.static_host, new.static_host),
			video_host = IF(new.video_host = '', domains.video_host, new.video_host),
			mail = IF(new.mail = '', domains.mail, new.mail), list = IF(?, '', domains.list)`,
		r.Drive, r.Find, r.Static, r.Video, r.Mail, clearList)
	return err
}

func (s *Store) setList(ctx context.Context, list string) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE domains SET list = ? WHERE id = 1`, list)
	return err
}
