package chunker

import (
	"testing"
)

var (
	chunkLen   = 4
	chunkIndex = 2
	filePath   = "./content.txt"
)

// func TestChunker(t *testing.T) {
// 	chunker := NewChunker(chunkLen)
// 	data, err := chunker.ReadChunk(uint32(chunkIndex), filePath)
// 	if err != nil {
// 		t.Fatal(err)
// 	}
// 	// t.Logf("DATA at Index %d Before %v", chunkIndex, string(data))

// 	t.Log(len(data))

// 	dataToAdd := []byte(`Hello I updated this chunk now it contains new data lit eum placeat nihil modi aspernatur ipsum eveniet. Corporis tempora perspiciatis e
//       os animi cupiditate in mollitia unde, dolore provident velit, vel molestiae repellat iste modi magni dolorem et. Nam v
//       ero quaerat asperiores ratione aut ab quos voluptates at recusandae obcaecati. Adipisci sit ipsa fugit tempore maiore
//       s ratione, asperiores fuga labore porro iusto alias facilis rerum officiis quia similique, iure voluptas qui deleniti nem
//       o sint dolores praesentium reiciendis voluptates perspiciatis Hello I updated this chunk now it contains new data lit eum placeat nihil modi aspernatur ipsum eveniet. Corporis tempora perspiciatis e
//       os animi cupiditate in mollitia unde, dolore provident velit, vel molestiae repellat iste modi magni dolorem et. Nam v
//       ero quaerat asperiores ratione aut ab quos voluptates at recusandae obcaecati. Adipisci sit ipsa fugit tempore maiore
//       rat asperiores ratione rat asperiores ratio
//       `)

// 	t.Log(len(dataToAdd))

// 	err = chunker.WriteChunk(filePath, uint32(chunkIndex), dataToAdd)
// 	if err != nil {
// 		t.Fatal(err)
// 	}

// 	data, err = chunker.ReadChunk(uint32(chunkIndex), filePath)
// 	if err != nil {
// 		t.Fatal(err)
// 	}

// 	// t.Logf("DATA at Index After %d %v", chunkIndex, string(data))
// }

func TestChunker(t *testing.T) {
	chunker := NewChunker(chunkLen)
	// chunks, err := chunker.ChunkFile(filePath)
	// if err != nil {
	// 	t.Fatal(err)
	// }
	// for _, chunk := range chunks {
	// 	t.Logf("CHUNKS %+v\n", chunk)
	// }
	dataToAdd := []byte(`Hello I updated this chunk now it contains new data`)

	t.Log(len(dataToAdd))

	err := chunker.WriteChunk(filePath, uint32(chunkIndex), dataToAdd)
	if err != nil {
		t.Fatal(err)
	}

	data, err := chunker.ReadChunk(uint32(chunkIndex), filePath)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("DATA at Index %d :\n\n%v", chunkIndex, string(data))

}
