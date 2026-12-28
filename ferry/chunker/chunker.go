package chunker

import (
	"crypto/sha256"
	"io"
	"os"
	"path/filepath"

	"github.com/uddinArsalan/ferry/types"
)

type Chunker struct {
	ChunkLen int
}

func NewChunker(chunkLen int) Chunker {
	return Chunker{ChunkLen: chunkLen}
}

func (c *Chunker) ChunkFile(filePath string) ([]types.Chunk, error) {
	file, err := os.Open(filePath)
	if err != nil {
		return []types.Chunk{}, err
	}
	defer file.Close()
	buf := make([]byte, c.ChunkLen*1024)
	chunkIdx := 0
	var chunks []types.Chunk
	for {
		n, err := file.Read(buf)
		if err == io.EOF {
			break
		}
		if err != nil {
			return []types.Chunk{}, err
		}
		chunk := types.Chunk{
			Index: uint32(chunkIdx),
			Hash:  sha256.Sum256(buf[:n]),
			Size:  uint32(len(buf[:n])),
		}
		chunks = append(chunks, chunk)
		chunkIdx++
	}
	return chunks, nil
}

func (c *Chunker) HashFile(filePath string) ([32]byte, error) {
	file, err := os.Open(filePath)
	if err != nil {
		return [32]byte{}, err
	}
	defer file.Close()

	hash := sha256.New()
	if _, err := io.Copy(hash, file); err != nil {
		return [32]byte{}, err
	}

	var sum [32]byte
	copy(sum[:], hash.Sum(nil))
	return sum, nil
}

func (c *Chunker) ReadChunk(chunkIdx uint32, filePath string) ([]byte, error) {
	file, err := os.Open(filePath)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	chunkSize := c.ChunkLen * 1024
	offset := chunkIdx * uint32(chunkSize)
	buf := make([]byte, chunkSize)
	n, err := file.ReadAt(buf, int64(offset))
	if err != nil {
		if err != io.EOF || n == 0 {
			return nil, err
		}
	}
	return buf[:min(n, chunkSize)], nil
}

func (c *Chunker) WriteChunk(filePath string, chunkIdx uint32, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(filePath), 0755); err != nil {
		return err
	}
	file, err := os.OpenFile(filePath, os.O_WRONLY|os.O_CREATE, 0644)
	if err != nil {
		return err
	}
	defer file.Close()
	chunkSize := c.ChunkLen * 1024
	offset := chunkIdx * uint32(chunkSize)

	_, err = file.WriteAt(data, int64(offset))
	if err != nil {
		return err
	}
	return nil
}
