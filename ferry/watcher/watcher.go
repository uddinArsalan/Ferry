package watcher

import (
	"errors"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/fsnotify/fsnotify"
	"github.com/uddinArsalan/ferry/types"
)

type Watcher struct {
	mu             *sync.Mutex
	activeWatchers map[string]*fsnotify.Watcher
	watchedDirs    map[string]struct{} // active watched dirs
	eventChan      chan types.Event
}

func NewWatcher(eventChan chan types.Event) (*Watcher, error) {
	return &Watcher{
		mu:             &sync.Mutex{},
		activeWatchers: map[string]*fsnotify.Watcher{},
		eventChan:      eventChan,
		watchedDirs:    make(map[string]struct{}),
	}, nil
}

func (w *Watcher) Close() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	var firstErr error
	for groupID, fw := range w.activeWatchers {
		if err := fw.Close(); err != nil && firstErr == nil {
			firstErr = err
		}
		delete(w.activeWatchers, groupID)
	}
	return firstErr
}

func (w *Watcher) WatchFile(dirPath string, groupID string) {
	if dirPath == "" || groupID == "" {
		return
	}
	w.mu.Lock()
	if _, ok := w.activeWatchers[groupID]; ok {
		w.mu.Unlock()
		return
	}
	fw, err := fsnotify.NewWatcher()
	if err != nil {
		w.mu.Unlock()
		log.Printf("Error in creating watcher for group %s: %v", groupID, err)
		return
	}
	w.activeWatchers[groupID] = fw
	w.mu.Unlock()

	dirs := make(chan string)
	rootDirPath, err := filepath.Abs(dirPath)
	if err != nil {
		log.Printf("error in path %v", err)
		return
	}
	rootDirPath = filepath.Clean(rootDirPath)
	go func() {
		defer close(dirs)
		if err := w.recursiveDir(rootDirPath, dirs); err != nil {
			log.Printf("Error in recursive dir: %v", err)
			return
		}
	}()

	for dir := range dirs {
		if err := fw.Add(dir); err != nil {
			log.Printf("Error in adding directory %v: %v", dir, err)
			continue
		}
		w.mu.Lock()
		w.watchedDirs[dir] = struct{}{}
		w.mu.Unlock()
	}

	go func() {
		for {
			select {
			case event, ok := <-fw.Events:
				if !ok {
					return
				}
				if event.Has(fsnotify.Chmod) {
					continue
				}
				isDirectory := false
				if event.Has(types.EventCreate) {
					info, err := os.Stat(event.Name)
					if err != nil {
						continue
					}
					if info.IsDir() {
						isDirectory = true
						if err := fw.Add(event.Name); err != nil {
							log.Printf("Error in adding directory %v: %v", event.Name, err)
							continue
						}
						w.mu.Lock()
						w.watchedDirs[event.Name] = struct{}{}
						w.mu.Unlock()
					}
				}
				if event.Has(types.EventRemove) {
					w.mu.Lock()
					_, isDir := w.watchedDirs[event.Name]
					if isDir {
						isDirectory = true
						// it is alreade removed if deleted
						fw.Remove(event.Name)
						delete(w.watchedDirs, event.Name)
					}
					w.mu.Unlock()
				}
				relPath, err := filepath.Rel(rootDirPath, event.Name)
				if err != nil || strings.HasPrefix(relPath, "..") {
					continue
				}
				if event.Has(types.EventRename) {
					isRemoved := false
					oldPath := event.Name
					_, err := os.Lstat(oldPath)
					if err != nil {
						if errors.Is(err, os.ErrNotExist) {
							isRemoved = true
						} else {
							continue
						}
					}
					if isRemoved {
						w.mu.Lock()
						_, isDir := w.watchedDirs[event.Name]
						if isDir {
							isDirectory = true
							// it is alreade removed if deleted
							fw.Remove(event.Name)
							delete(w.watchedDirs, event.Name)
						}
						w.mu.Unlock()
						w.eventChan <- types.Event{
							Path:    relPath,
							Op:      types.EventRemove,
							GroupID: groupID,
							RootDir: rootDirPath,
							IsDir:   isDirectory,
						}
						continue
					}
				}
				w.eventChan <- types.Event{
					Path:    relPath,
					Op:      types.EventType(event.Op),
					GroupID: groupID,
					RootDir: rootDirPath,
					IsDir:   isDirectory,
				}
			case err, ok := <-fw.Errors:
				if !ok {
					return
				}
				log.Println("error:", err)
			}
		}
	}()
}

func (w *Watcher) recursiveDir(dirPath string, dirs chan string) error {
	dirs <- dirPath
	entries, err := os.ReadDir(dirPath)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if entry.IsDir() {
			if err = w.recursiveDir(filepath.Join(dirPath, entry.Name()), dirs); err != nil {
				return err
			}
		}
	}
	return nil
}
