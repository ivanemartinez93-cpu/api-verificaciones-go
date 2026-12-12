package repository

import (
	"context"
	"errors"

	"github.com/ivanemartinez93-cpu/api-verificaciones-go/internal/model"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

var ErrMissing = errors.New("verification not found")
var ErrDuplicate = errors.New("verification ID already exists")

type Store struct{ pool *pgxpool.Pool }

func New(pool *pgxpool.Pool) *Store { return &Store{pool: pool} }

func (s *Store) Create(ctx context.Context, item model.Verification) (model.Verification, error) {
	err := s.pool.QueryRow(ctx, `
		INSERT INTO verifications(id, source, status, sha256)
		VALUES ($1, $2, $3, $4)
		RETURNING created_at
	`, item.ID, item.Source, item.Status, item.SHA256).Scan(&item.CreatedAt)
	var pgerr *pgconn.PgError
	if errors.As(err, &pgerr) && pgerr.Code == "23505" {
		return model.Verification{}, ErrDuplicate
	}
	return item, err
}

func (s *Store) Get(ctx context.Context, id string) (model.Verification, error) {
	var item model.Verification
	err := s.pool.QueryRow(ctx, `
		SELECT id, source, status, sha256, created_at
		FROM verifications WHERE id = $1
	`, id).Scan(&item.ID, &item.Source, &item.Status, &item.SHA256, &item.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return model.Verification{}, ErrMissing
	}
	return item, err
}

func (s *Store) Update(ctx context.Context, item model.Verification) (model.Verification, error) {
	err := s.pool.QueryRow(ctx, `
        UPDATE verifications SET source=$2, status=$3, sha256=$4
        WHERE id=$1 RETURNING created_at
    `, item.ID, item.Source, item.Status, item.SHA256).Scan(&item.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return model.Verification{}, ErrMissing
	}
	return item, err
}

func (s *Store) Delete(ctx context.Context, id string) error {
	tag, err := s.pool.Exec(ctx, "DELETE FROM verifications WHERE id=$1", id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrMissing
	}
	return nil
}
