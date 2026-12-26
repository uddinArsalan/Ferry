package watcher

import (
	"log"
	"os"
	"path/filepath"
	"sync"

	"github.com/fsnotify/fsnotify"
	"github.com/uddinArsalan/ferry/types"
)

type Watcher struct {
	mu             *sync.Mutex
	activeWatchers map[string]struct{}
	eventChan      chan types.Event
	watcher        *fsnotify.Watcher
}

func NewWatcher(eventChan chan types.Event) (*Watcher, error) {
	watcher, err := fsnotify.NewWatcher()
	if err != nil {
		log.Printf("Error in creating watcher")
		return nil, err
	}
	return &Watcher{
		mu:             &sync.Mutex{},
		activeWatchers: map[string]struct{}{},
		eventChan:      eventChan,
		watcher:        watcher,
	}, nil
}

func (w *Watcher) Close() error {
	return w.watcher.Close()
}

func (w *Watcher) WatchFile(dirPath string, groupID string) {
	w.mu.Lock()
	_, ok := w.activeWatchers[groupID]
	if ok {
		log.Println("watcher already exists for this group")
		return
	}
	defer w.mu.Unlock()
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
		if err := w.watcher.Add(dir); err != nil {
			log.Printf("Error in adding directory %v: %v", dir, err)
			return
		}
	}

	go func() {
		for {
			select {
			case event, ok := <-w.watcher.Events:
				if !ok {
					return
				}
				if event.Has(fsnotify.Chmod) {
					continue
				}
				if event.Has(types.EventCreate) {
					info, err := os.Stat(event.Name)
					if err != nil {
						continue
					}
					if info.IsDir() {
						if err := w.watcher.Add(event.Name); err != nil {
							log.Printf("Error in adding directory %v: %v", event.Name, err)
							return
						}
					}
				}
				relPath, err := filepath.Rel(rootDirPath, event.Name)
				if err != nil {
					log.Printf("error in relative path %v", err)
					continue
				}
				w.eventChan <- types.Event{
					Path:    relPath,
					Op:      types.EventType(event.Op),
					GroupID: groupID,
					RootDir: rootDirPath,
				}
			case err, ok := <-w.watcher.Errors:
				if !ok {
					return
				}
				log.Println("error:", err)
			}
		}
	}()
	w.activeWatchers[groupID] = struct{}{}
}

func (w *Watcher) recursiveDir(dirPath string, dirs chan string) error {
	dirs <- dirPath
	entries, err := os.ReadDir(dirPath)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if entry.IsDir() {
			if err = w.recursiveDir(dirPath+"/"+entry.Name(), dirs); err != nil {
				return err
			}
		}
	}
	return nil
}
