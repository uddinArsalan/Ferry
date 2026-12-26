package cli

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/uddinArsalan/ferry/config"
)

func filePaths(dirPath string, files []string) []string {
	entries, err := os.ReadDir(dirPath)
	if err != nil {
		return files
	}

	for _, entry := range entries {
		fullPath := filepath.Join(dirPath, entry.Name())
		if entry.IsDir() {
			files = filePaths(fullPath, files)
		} else {
			files = append(files, fullPath)
		}
	}
	return files
}

func (c *Cli) chunkAndHashFile(dirPath string) {
	for _, file := range filePaths(dirPath, nil) {
		filePath, err := filepath.Abs(file)
		if err != nil {
			continue
		}
		fileHash, err := c.chunker.HashFile(filePath)
		if err != nil {
			c.reportError("error hashing file", err)
			continue
		}
		chunks, err := c.chunker.ChunkFile(filePath)
		if err != nil {
			c.reportError("error chunking file", err)
			continue
		}
		if err = c.sqliteDB.UpdateChunks(c.ctx, filePath, fileHash, chunks); err != nil {
			c.reportError("error updating chunks", err)
		}
	}
}

func (c *Cli) Start() error {
	if err := c.initPeer(); err != nil {
		return fmt.Errorf("initialize peer: %w", err)
	}
	currPeerID, err := c.pm.GetPeerId()
	if err != nil {
		return fmt.Errorf("get local peer ID: %w", err)
	}
	localDirMap, err := config.GetLocalDirs(currPeerID)
	if err != nil {
		return fmt.Errorf("read local directory config: %w", err)
	}
	for groupID, localDir := range localDirMap {
		info, statErr := os.Stat(localDir)
		if statErr != nil || !info.IsDir() {
			if statErr != nil {
				c.l.Printf("Skipping local folder %q for group %s: %v", localDir, groupID, statErr)
			} else {
				c.l.Printf("Skipping local folder %q for group %s: path is not a directory", localDir, groupID)
			}
			continue
		}
		if err = c.pm.AddPeerToGroup(currPeerID, groupID, localDir); err != nil {
			c.l.Printf("Skipping local folder %q for group %s: %v", localDir, groupID, err)
			continue
		}
		go c.watcher.WatchFile(localDir, groupID)
		c.chunkAndHashFile(localDir)
	}
	return nil
}
