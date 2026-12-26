package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"

	_ "modernc.org/sqlite"

	"github.com/uddinArsalan/ferry/types"
)

type DB struct {
	db *sql.DB
}

func NewDB() (*DB, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}

	ferryDir := filepath.Join(home, ".ferry")

	err = os.MkdirAll(ferryDir, 0700)
	if err != nil {
		return nil, err
	}

	dbPath := filepath.Join(ferryDir, "metadata.db")
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return nil, err
	}

	return &DB{
		db: db,
	}, nil
}

func (d *DB) UpdateChunks(
	ctx context.Context,
	filePath string, fileHash [32]byte,
	chunks []types.Chunk,
) error {
	tx, err := d.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	query := `
        INSERT INTO file_manifests (path, file_hash)
        VALUES (?, ?)
        ON CONFLICT(path)
        DO UPDATE SET file_hash = excluded.file_hash
    `

	_, err = tx.ExecContext(ctx, query, filePath, fileHash)
	if err != nil {
		return err
	}

	var manifestID int64

	err = tx.QueryRowContext(
		ctx,
		"SELECT id FROM file_manifests WHERE path = ?",
		filePath,
	).Scan(&manifestID)

	if err != nil {
		return err
	}

	_, err = tx.ExecContext(
		ctx,
		"DELETE FROM chunks WHERE manifest_id = ?",
		manifestID,
	)
	if err != nil {
		return err
	}

	stmt, err := tx.PrepareContext(ctx, `
        INSERT INTO chunks (
            manifest_id, chunk_index, chunk_hash, chunk_size
        ) VALUES (?, ?, ?, ?)
    `)
	if err != nil {
		return err
	}
	defer stmt.Close()

	for _, chunk := range chunks {
		_, err = stmt.ExecContext(
			ctx,
			manifestID,
			chunk.Index,
			chunk.Hash,
			chunk.Size,
		)
		if err != nil {
			return err
		}
	}

	return tx.Commit()
}

var (
	ErrNoChunkFound = errors.New("no chunk found")
)

func (d *DB) GetChunks(ctx context.Context, filePath string) ([]types.Chunk, error) {
	var manifestID int64

	err := d.db.QueryRowContext(
		ctx,
		"SELECT id FROM file_manifests WHERE path = ?",
		filePath,
	).Scan(&manifestID)

	if err != nil {
		return []types.Chunk{}, err
	}

	rows, err := d.db.QueryContext(ctx,
		"SELECT chunk_index,chunk_hash,chunk_size FROM chunks WHERE manifest_id = ?",
		manifestID,
	)
	var chunks []types.Chunk
	for rows.Next() {
		var chunk types.Chunk
		if err := rows.Scan(&chunk.Index, &chunk.Hash, &chunk.Size); err != nil {
			return []types.Chunk{}, err
		}
		chunks = append(chunks, chunk)
	}

	if err := rows.Err(); err != nil {
		return []types.Chunk{}, err
	}

	return chunks, nil
}
