package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strings"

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

	dbName := "metadata.db"
	if svc := os.Getenv("FERRY_KEYRING_SERVICE"); svc != "" && svc != "ferry" {
		dbName = "metadata_" + filepath.Base(svc) + ".db"
	}
	dbPath := filepath.Join(ferryDir, dbName)
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return nil, err
	}

	if err := ensureSchema(db); err != nil {
		_ = db.Close()
		return nil, err
	}

	return &DB{
		db: db,
	}, nil
}

func ensureSchema(db *sql.DB) error {
	_, err := db.Exec(`
		CREATE TABLE IF NOT EXISTS file_manifests (
			id INTEGER PRIMARY KEY,
			file_hash BLOB NOT NULL,
			path TEXT NOT NULL UNIQUE,
			created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
			updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
		);
		CREATE TABLE IF NOT EXISTS chunks (
			id INTEGER PRIMARY KEY,
			manifest_id INTEGER,
			chunk_index INTEGER,
			chunk_hash BLOB NOT NULL,
			chunk_size INTEGER,
			FOREIGN KEY (manifest_id) REFERENCES file_manifests(id)
		);
	`)
	return err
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

	_, err = tx.ExecContext(ctx, query, filePath, fileHash[:])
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
			chunk.Hash[:],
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
	if err != nil {
		return []types.Chunk{}, err
	}
	defer rows.Close()

	var chunks []types.Chunk
	for rows.Next() {
		var chunk types.Chunk
		var chunkHashData []byte
		if err := rows.Scan(&chunk.Index, &chunkHashData, &chunk.Size); err != nil {
			return []types.Chunk{}, err
		}
		copy(chunk.Hash[:], chunkHashData)
		chunks = append(chunks, chunk)
	}

	if err := rows.Err(); err != nil {
		return []types.Chunk{}, err
	}

	return chunks, nil
}

func (d *DB) RemoveFileAndChunks(ctx context.Context, filePath string) error {
	tx, err := d.db.BeginTx(ctx, &sql.TxOptions{})
	if err != nil {
		return err
	}

	defer tx.Rollback()

	var manifestID int64
	query := "SELECT id FROM file_manifests WHERE path = ?"
	row := tx.QueryRowContext(ctx, query, filePath)
	if err := row.Scan(&manifestID); err != nil {
		if err == sql.ErrNoRows {
			return nil
		}
		return err
	}
	// first remove chunks of this file if it exists
	query = "DELETE FROM chunks WHERE manifest_id = ?"
	_, err = tx.ExecContext(ctx, query, manifestID)
	if err != nil {
		return err
	}

	query = "DELETE FROM file_manifests WHERE id = ?"
	_, err = tx.ExecContext(ctx, query, manifestID)
	if err != nil {
		return err
	}

	return tx.Commit()
}

func (d *DB) RemoveNestedFileAndChunks(ctx context.Context, dirPath string) error {
	tx, err := d.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	dirPath = filepath.ToSlash(dirPath)
	prefix := strings.TrimRight(dirPath, "/") + "/"

	_, err = tx.ExecContext(ctx, `
        DELETE FROM chunks
        WHERE manifest_id IN (
            SELECT id
            FROM file_manifests
            WHERE path = ?
               OR substr(path, 1, length(?)) = ?
        );
    `, dirPath, prefix, prefix)
	if err != nil {
		return err
	}

	_, err = tx.ExecContext(ctx, `
        DELETE FROM file_manifests
        WHERE path = ?
           OR substr(path, 1, length(?)) = ?
    `, dirPath, prefix, prefix)
	if err != nil {
		return err
	}

	return tx.Commit()
}
