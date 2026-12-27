// Package staff is the login that the three back offices share, and what is done to its accounts.
package staff

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"math/big"
	"regexp"
	"time"

	"github.com/go-sql-driver/mysql"
	"golang.org/x/crypto/bcrypt"
)

const bcryptCost = 12

var (
	ErrNotFound     = errors.New("no such account")
	ErrStopped      = errors.New("account is stopped")
	ErrAccountTaken = errors.New("account name is taken")
)

// Accounts says which accounts are meant: a table and, in it, who. kols and staff name the seven columns of the login
// alike, so every statement here serves both. Neither part is ever input.
type Accounts struct{ table, who string }

var (
	Kols      = Accounts{"kols", "TRUE"}
	Everyone  = Accounts{"staff", "TRUE"}
	Reviewers = Accounts{"staff", "NOT admin"}
	Admins    = Accounts{"staff", "admin"}
)

type Store struct{ DB *sql.DB }

type account struct {
	ID      uint64
	Hash    string
	Secret  []byte // sealed; nil until a phone is bound
	Step    int64
	Stopped bool
}

func (s *Store) byName(ctx context.Context, a Accounts, name string) (acc account, err error) {
	err = s.DB.QueryRowContext(ctx,
		`SELECT id, password_hash, totp_secret, totp_step, stopped FROM `+a.table+` WHERE account = ? AND `+a.who, name).
		Scan(&acc.ID, &acc.Hash, &acc.Secret, &acc.Step, &acc.Stopped)
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrNotFound
	}
	return acc, err
}

func (s *Store) byToken(ctx context.Context, a Accounts, tokenHash []byte) (id uint64, err error) {
	err = s.DB.QueryRowContext(ctx, `SELECT id FROM `+a.table+` WHERE token_hash = ? AND `+a.who, tokenHash).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrNotFound
	}
	return id, err
}

// bind ends the first login: the password somebody chose, the phone and the token count from the same moment on.
// hash is the one the login began with, so a reset or a stop since then ends it here, and nobody has to look for logins
// that are under way.
func (s *Store) bind(ctx context.Context, a Accounts, id uint64, hash, newHash string, secret []byte, step int64, tokenHash []byte, now time.Time) (bool, error) {
	return s.one(ctx, `UPDATE `+a.table+` SET password_hash = ?, totp_secret = ?, totp_step = ?, token_hash = ?, last_login_at = ?
		WHERE id = ? AND password_hash = ? AND totp_secret IS NULL AND NOT stopped`, newHash, secret, step, tokenHash, now, id, hash)
}

// login ends every other login; that totp_step must grow lets one of two that use the same code through.
func (s *Store) login(ctx context.Context, a Accounts, id uint64, hash string, step int64, tokenHash []byte, now time.Time) (bool, error) {
	return s.one(ctx, `UPDATE `+a.table+` SET totp_step = ?, token_hash = ?, last_login_at = ?
		WHERE id = ? AND password_hash = ? AND totp_step < ? AND NOT stopped`, step, tokenHash, now, id, hash, step)
}

func (s *Store) one(ctx context.Context, q string, args ...any) (bool, error) {
	res, err := s.DB.ExecContext(ctx, q, args...)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n == 1, err
}

// ValidAccount: no capitals and no letters that look alike across alphabets, since people read it to each other.
var ValidAccount = regexp.MustCompile(`^[a-z0-9_]{3,32}$`).MatchString

// CreateKol and CreateStaff return the temporary password, which nobody can ask for again.
func CreateKol(ctx context.Context, tx *sql.Tx, account, name string, fansBase uint32, now time.Time) (string, error) {
	return create(ctx, tx, `INSERT INTO kols (account, password_hash, name, fans_base, created_at) VALUES (?, ?, ?, ?, ?)`, account, name, fansBase, now)
}

func CreateStaff(ctx context.Context, tx *sql.Tx, account, name string, admin bool, now time.Time) (string, error) {
	return create(ctx, tx, `INSERT INTO staff (account, password_hash, name, admin, created_at) VALUES (?, ?, ?, ?, ?)`, account, name, admin, now)
}

func create(ctx context.Context, tx *sql.Tx, q, account, name string, more any, now time.Time) (string, error) {
	password, hash := temporary()
	_, err := tx.ExecContext(ctx, q, account, hash, name, more, now)
	var me *mysql.MySQLError
	if errors.As(err, &me) && me.Number == 1062 {
		err = ErrAccountTaken
	}
	return password, err
}

// Reset makes the account new again, with a temporary password, and ends its login.
func Reset(ctx context.Context, tx *sql.Tx, a Accounts, id uint64) (account, name, password string, err error) {
	var stopped bool
	err = tx.QueryRowContext(ctx, `SELECT account, name, stopped FROM `+a.table+` WHERE id = ? AND `+a.who+` FOR UPDATE`, id).Scan(&account, &name, &stopped)
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrNotFound
	} else if err == nil && stopped {
		err = ErrStopped
	}
	if err != nil {
		return "", "", "", err
	}
	password, hash := temporary()
	_, err = tx.ExecContext(ctx, `UPDATE `+a.table+` SET password_hash = ?, totp_secret = NULL, totp_step = 0, token_hash = NULL WHERE id = ?`, hash, id)
	return account, name, password, err
}

// SetStopped locks the account's row first: for a KOL, a verdict holds it FOR SHARE (concurrency rule 6).
func SetStopped(ctx context.Context, tx *sql.Tx, a Accounts, id uint64, stopped bool) (name string, err error) {
	err = tx.QueryRowContext(ctx, `SELECT name FROM `+a.table+` WHERE id = ? AND `+a.who+` FOR UPDATE`, id).Scan(&name)
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrNotFound
	}
	if err != nil {
		return "", err
	}
	_, err = tx.ExecContext(ctx, `UPDATE `+a.table+` SET stopped = ?, token_hash = IF(?, NULL, token_hash) WHERE id = ?`, stopped, stopped, id)
	return name, err
}

// temporary leaves out 0, 1, I, L and O: somebody reads this password from a screen or a message and types it.
func temporary() (password, hash string) {
	const letters = "ABCDEFGHJKMNPQRSTUVWXYZ23456789"
	b := []byte("XXXX-XXXX-XXXX")
	for i := range b {
		if b[i] == 'X' {
			n, _ := rand.Int(rand.Reader, big.NewInt(int64(len(letters)))) // crypto/rand does not fail, it ends the process
			b[i] = letters[n.Int64()]
		}
	}
	h, _ := bcrypt.GenerateFromPassword(b, bcryptCost) // fails only over 72 bytes
	return string(b), string(h)
}

// Write does something and puts it into the log, both or neither.
func Write(ctx context.Context, db *sql.DB, staffID uint64, now time.Time, do func(tx *sql.Tx) (what string, err error)) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	what, err := do(tx)
	if err == nil {
		err = Log(ctx, tx, staffID, what, now)
	}
	if err != nil {
		return err
	}
	return tx.Commit()
}

// Log adds a line to the book of who did what, in the transaction that does it. staffID 0 is a command on the server.
func Log(ctx context.Context, tx *sql.Tx, staffID uint64, what string, now time.Time) error {
	if r := []rune(what); len(r) > 255 {
		what = string(r[:255])
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO logs (staff_id, what, created_at) VALUES (NULLIF(?, 0), ?, ?)`, staffID, what, now)
	return err
}
