package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"gochat/internal/auth"
)

type AuthRepo struct {
	db *DB
}

func NewAuthRepo(db *DB) *AuthRepo {
	return &AuthRepo{db: db}
}

var _ auth.Repository = (*AuthRepo)(nil)

func formatTime(t time.Time) string {
	return t.UTC().Format(time.RFC3339Nano)
}

func parseTime(raw string) time.Time {
	t, _ := time.Parse(time.RFC3339Nano, raw)
	return t.UTC()
}

func parseNullableTime(ns sql.NullString) *time.Time {
	if !ns.Valid || ns.String == "" {
		return nil
	}
	t := parseTime(ns.String)
	return &t
}

func mapSQLiteErr(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, sql.ErrNoRows) {
		return auth.ErrNotFound
	}
	if strings.Contains(err.Error(), "UNIQUE constraint failed") {
		return auth.ErrValidation
	}
	return err
}

func scanUser(scanner interface{ Scan(...any) error }) (auth.User, error) {
	var u auth.User
	var role string
	var active int
	var created string
	if err := scanner.Scan(&u.ID, &u.Login, &u.DisplayName, &role, &active, &created); err != nil {
		return auth.User{}, mapSQLiteErr(err)
	}
	u.Role = auth.Role(role)
	u.Active = active == 1
	u.CreatedAt = parseTime(created)
	return u, nil
}

func scanInvite(scanner interface{ Scan(...any) error }) (auth.Invite, error) {
	var inv auth.Invite
	var created, expires string
	var usedBy sql.NullInt64
	var usedAt, revokedAt sql.NullString
	if err := scanner.Scan(&inv.ID, &inv.TokenHash, &inv.CreatedBy, &created, &expires, &usedBy, &usedAt, &revokedAt); err != nil {
		return auth.Invite{}, mapSQLiteErr(err)
	}
	inv.CreatedAt = parseTime(created)
	inv.ExpiresAt = parseTime(expires)
	if usedBy.Valid {
		id := usedBy.Int64
		inv.UsedBy = &id
	}
	inv.UsedAt = parseNullableTime(usedAt)
	inv.RevokedAt = parseNullableTime(revokedAt)
	return inv, nil
}

func (r *AuthRepo) RegisterWithInvite(ctx context.Context, inviteHash, passwordHash []byte, login, displayName string, now time.Time) (auth.User, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return auth.User{}, err
	}
	defer tx.Rollback()

	var inviteID int64
	var expires string
	var usedAt, revokedAt sql.NullString
	if err := tx.QueryRowContext(ctx, `SELECT id, expires_at, used_at, revoked_at FROM invites WHERE token_hash = ?`, inviteHash).Scan(&inviteID, &expires, &usedAt, &revokedAt); err != nil {
		return auth.User{}, mapSQLiteErr(err)
	}
	if usedAt.Valid || revokedAt.Valid || !now.UTC().Before(parseTime(expires)) {
		return auth.User{}, auth.ErrInvalidInvite
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO users(login, display_name, password_hash, role, active, created_at) VALUES (?, ?, ?, 'user', 1, ?)`, login, displayName, passwordHash, formatTime(now))
	if err != nil {
		return auth.User{}, mapSQLiteErr(err)
	}
	userID, err := res.LastInsertId()
	if err != nil {
		return auth.User{}, err
	}
	res, err = tx.ExecContext(ctx, `UPDATE invites SET used_by = ?, used_at = ? WHERE id = ? AND used_at IS NULL AND revoked_at IS NULL`, userID, formatTime(now), inviteID)
	if err != nil {
		return auth.User{}, err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return auth.User{}, auth.ErrInvalidInvite
	}
	if err := joinGeneralTx(ctx, tx, userID, now); err != nil {
		return auth.User{}, err
	}
	if err := tx.Commit(); err != nil {
		return auth.User{}, err
	}
	return auth.User{ID: userID, Login: login, DisplayName: displayName, Role: auth.RoleUser, Active: true, CreatedAt: now.UTC()}, nil
}

func (r *AuthRepo) CreateInitialAdmin(ctx context.Context, login, displayName string, passwordHash []byte) (auth.User, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return auth.User{}, err
	}
	defer tx.Rollback()
	var count int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM users`).Scan(&count); err != nil {
		return auth.User{}, err
	}
	if count > 0 {
		return auth.User{}, auth.ErrAlreadyInitialized
	}
	now := time.Now().UTC()
	res, err := tx.ExecContext(ctx, `INSERT INTO users(login, display_name, password_hash, role, active, created_at) VALUES (?, ?, ?, 'admin', 1, ?)`, login, displayName, passwordHash, formatTime(now))
	if err != nil {
		return auth.User{}, mapSQLiteErr(err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return auth.User{}, err
	}
	if err := joinGeneralTx(ctx, tx, id, now); err != nil {
		return auth.User{}, err
	}
	if err := tx.Commit(); err != nil {
		return auth.User{}, err
	}
	return auth.User{ID: id, Login: login, DisplayName: displayName, Role: auth.RoleAdmin, Active: true, CreatedAt: now}, nil
}

func (r *AuthRepo) CreateSession(ctx context.Context, session auth.Session) error {
	_, err := r.db.ExecContext(ctx, `INSERT INTO sessions(token_hash, user_id, created_at, expires_at, revoked_at) VALUES (?, ?, ?, ?, NULL)`, session.TokenHash, session.UserID, formatTime(session.CreatedAt), formatTime(session.ExpiresAt))
	return mapSQLiteErr(err)
}

func (r *AuthRepo) SessionUser(ctx context.Context, tokenHash []byte, now time.Time) (auth.Session, auth.User, error) {
	var s auth.Session
	var created, expires string
	var revoked sql.NullString
	err := r.db.QueryRowContext(ctx, `SELECT token_hash, user_id, created_at, expires_at, revoked_at FROM sessions WHERE token_hash = ?`, tokenHash).
		Scan(&s.TokenHash, &s.UserID, &created, &expires, &revoked)
	if err != nil {
		return auth.Session{}, auth.User{}, mapSQLiteErr(err)
	}
	s.CreatedAt = parseTime(created)
	s.ExpiresAt = parseTime(expires)
	s.RevokedAt = parseNullableTime(revoked)
	if s.RevokedAt != nil || !now.UTC().Before(s.ExpiresAt) {
		return auth.Session{}, auth.User{}, auth.ErrInvalidCredentials
	}
	user, err := r.UserByID(ctx, s.UserID)
	if err != nil {
		return auth.Session{}, auth.User{}, err
	}
	if !user.Active {
		return auth.Session{}, auth.User{}, auth.ErrInvalidCredentials
	}
	return s, user, nil
}

func (r *AuthRepo) RevokeSession(ctx context.Context, tokenHash []byte) error {
	res, err := r.db.ExecContext(ctx, `UPDATE sessions SET revoked_at = ? WHERE token_hash = ? AND revoked_at IS NULL`, formatTime(time.Now()), tokenHash)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return auth.ErrNotFound
	}
	return nil
}

func (r *AuthRepo) RevokeOtherSessions(ctx context.Context, userID int64, exceptTokenHash []byte) error {
	_, err := r.db.ExecContext(ctx, `UPDATE sessions SET revoked_at = ? WHERE user_id = ? AND token_hash != ? AND revoked_at IS NULL`, formatTime(time.Now()), userID, exceptTokenHash)
	return err
}

func (r *AuthRepo) UpdatePasswordAndRevokeSessions(ctx context.Context, userID int64, passwordHash, exceptTokenHash []byte) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, `UPDATE users SET password_hash = ? WHERE id = ?`, passwordHash, userID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return auth.ErrNotFound
	}
	if _, err := tx.ExecContext(ctx, `UPDATE sessions SET revoked_at = ? WHERE user_id = ? AND token_hash != ? AND revoked_at IS NULL`, formatTime(time.Now()), userID, exceptTokenHash); err != nil {
		return err
	}
	return tx.Commit()
}

func (r *AuthRepo) CreateInvite(ctx context.Context, invite auth.Invite) error {
	_, err := r.db.ExecContext(ctx, `INSERT INTO invites(token_hash, created_by, created_at, expires_at) VALUES (?, ?, ?, ?)`, invite.TokenHash, invite.CreatedBy, formatTime(invite.CreatedAt), formatTime(invite.ExpiresAt))
	return mapSQLiteErr(err)
}

func (r *AuthRepo) ListInvites(ctx context.Context) ([]auth.Invite, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT id, token_hash, created_by, created_at, expires_at, used_by, used_at, revoked_at FROM invites ORDER BY id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []auth.Invite
	for rows.Next() {
		inv, err := scanInvite(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, inv)
	}
	return out, rows.Err()
}

func (r *AuthRepo) RevokeInvite(ctx context.Context, inviteID int64, now time.Time) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var usedAt sql.NullString
	var revokedAt sql.NullString
	if err := tx.QueryRowContext(ctx, `SELECT used_at, revoked_at FROM invites WHERE id = ?`, inviteID).Scan(&usedAt, &revokedAt); err != nil {
		return mapSQLiteErr(err)
	}
	if usedAt.Valid {
		return auth.ErrValidation
	}
	if revokedAt.Valid {
		return nil
	}
	if _, err := tx.ExecContext(ctx, `UPDATE invites SET revoked_at = ? WHERE id = ?`, formatTime(now), inviteID); err != nil {
		return err
	}
	return tx.Commit()
}

func (r *AuthRepo) ListUsers(ctx context.Context) ([]auth.User, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT id, login, display_name, role, active, created_at FROM users ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []auth.User
	for rows.Next() {
		u, err := scanUser(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

func (r *AuthRepo) UserByID(ctx context.Context, userID int64) (auth.User, error) {
	row := r.db.QueryRowContext(ctx, `SELECT id, login, display_name, role, active, created_at FROM users WHERE id = ?`, userID)
	return scanUser(row)
}

func (r *AuthRepo) UserByLogin(ctx context.Context, normalizedLogin string) (auth.User, []byte, error) {
	var u auth.User
	var role, created string
	var active int
	var hash []byte
	err := r.db.QueryRowContext(ctx, `SELECT id, login, display_name, role, active, created_at, password_hash FROM users WHERE login = ?`, normalizedLogin).
		Scan(&u.ID, &u.Login, &u.DisplayName, &role, &active, &created, &hash)
	if err != nil {
		return auth.User{}, nil, mapSQLiteErr(err)
	}
	u.Role = auth.Role(role)
	u.Active = active == 1
	u.CreatedAt = parseTime(created)
	return u, hash, nil
}

func (r *AuthRepo) DeactivateUser(ctx context.Context, actorID, targetID int64, now time.Time) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	actor, err := scanUser(tx.QueryRowContext(ctx, `SELECT id, login, display_name, role, active, created_at FROM users WHERE id = ?`, actorID))
	if err != nil {
		if errors.Is(err, auth.ErrNotFound) {
			return auth.ErrForbidden
		}
		return err
	}
	if !actor.Active || actor.Role != auth.RoleAdmin || actorID == targetID {
		return auth.ErrForbidden
	}
	target, err := scanUser(tx.QueryRowContext(ctx, `SELECT id, login, display_name, role, active, created_at FROM users WHERE id = ?`, targetID))
	if err != nil {
		return err
	}
	if target.Role == auth.RoleAdmin && target.Active {
		var admins int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM users WHERE role = 'admin' AND active = 1`).Scan(&admins); err != nil {
			return err
		}
		if admins <= 1 {
			return auth.ErrForbidden
		}
	}
	if _, err := tx.ExecContext(ctx, `UPDATE users SET active = 0 WHERE id = ?`, targetID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE sessions SET revoked_at = ? WHERE user_id = ? AND revoked_at IS NULL`, formatTime(now), targetID); err != nil {
		return err
	}
	return tx.Commit()
}
