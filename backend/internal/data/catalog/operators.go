package catalog

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
)

// Operator is a platform desk user, auto-registered on first Google sign-in
// from an allowed email domain.
type Operator struct {
	ID          string     `json:"id"`
	Email       string     `json:"email"`
	Name        string     `json:"name"`
	Picture     string     `json:"picture"`
	Role        string     `json:"role"`
	CreatedAt   time.Time  `json:"created_at"`
	LastLoginAt *time.Time `json:"last_login_at,omitempty"`
}

// UpsertOperator registers or refreshes an operator by email (case-insensitive)
// and stamps last_login_at.
func (s *Store) UpsertOperator(ctx context.Context, email, name, picture string) (Operator, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	if email == "" {
		return Operator{}, errors.New("catalog: empty operator email")
	}
	row := s.db.QueryRowContext(ctx, `
		INSERT INTO operators (id, email, name, picture, last_login_at)
		VALUES ($1, $2, $3, $4, now())
		ON CONFLICT (email) DO UPDATE SET
		  name = CASE WHEN EXCLUDED.name = '' THEN operators.name ELSE EXCLUDED.name END,
		  picture = CASE WHEN EXCLUDED.picture = '' THEN operators.picture ELSE EXCLUDED.picture END,
		  last_login_at = now()
		RETURNING id, email, name, picture, role, created_at, last_login_at`,
		uuid.NewString(), email, name, picture)
	return scanOperator(row)
}

func (s *Store) GetOperator(ctx context.Context, id string) (Operator, error) {
	return scanOperator(s.db.QueryRowContext(ctx,
		`SELECT id, email, name, picture, role, created_at, last_login_at FROM operators WHERE id = $1`, id))
}

func (s *Store) ListOperators(ctx context.Context) ([]Operator, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, email, name, picture, role, created_at, last_login_at FROM operators ORDER BY email`)
	if err != nil {
		return nil, fmt.Errorf("catalog: list operators: %w", err)
	}
	defer rows.Close()
	var out []Operator
	for rows.Next() {
		o, err := scanOperator(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, o)
	}
	return out, rows.Err()
}

func scanOperator(row interface{ Scan(...any) error }) (Operator, error) {
	var o Operator
	var last sql.NullTime
	err := row.Scan(&o.ID, &o.Email, &o.Name, &o.Picture, &o.Role, &o.CreatedAt, &last)
	if errors.Is(err, sql.ErrNoRows) {
		return Operator{}, ErrNotFound
	}
	if err != nil {
		return Operator{}, err
	}
	o.LastLoginAt = nullTime(last)
	return o, nil
}
