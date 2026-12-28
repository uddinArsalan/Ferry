package types

import "github.com/fsnotify/fsnotify"

type EventType = fsnotify.Op

const (
	EventCreate   = fsnotify.Create
	EventRename   = fsnotify.Rename
	EventRemove   = fsnotify.Remove
	EventModified = fsnotify.Write
)

type Event struct {
	Path    string // rel path (wrt the root)
	RootDir string // root dir (sync)
	Op      EventType
	GroupID string
	IsDir   bool
}
