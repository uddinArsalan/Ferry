package sqlite

import (
	"context"
	"testing"
)

func TestSqlLite(t *testing.T) {
	db, err := NewDB()
	if err != nil {
		t.Fatal(err)
	}
	chunks, err := db.GetChunks(context.Background(), "../content.txt")
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("chunks %v", chunks)
}
