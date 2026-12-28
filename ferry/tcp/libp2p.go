package tcp

import (
	"bufio"
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/libp2p/go-libp2p"
	"github.com/libp2p/go-libp2p/core/crypto"
	"github.com/libp2p/go-libp2p/core/host"
	"github.com/libp2p/go-libp2p/core/network"
	"github.com/libp2p/go-libp2p/core/peer"
	"github.com/libp2p/go-libp2p/core/protocol"
	"github.com/libp2p/go-libp2p/p2p/net/connmgr"
	libp2ptls "github.com/libp2p/go-libp2p/p2p/security/tls"
	"github.com/libp2p/go-libp2p/p2p/transport/tcp"
	"github.com/uddinArsalan/ferry/chunker"
	"github.com/uddinArsalan/ferry/config"
	"github.com/uddinArsalan/ferry/peers"
	"github.com/uddinArsalan/ferry/sqlite"
	"github.com/uddinArsalan/ferry/types"
)

type Node struct {
	ctx       context.Context
	node      host.Host
	pm        *peers.PeerManager
	eventChan chan types.Event
	ticker    *time.Ticker
	log       *log.Logger
	sqliteDB  *sqlite.DB
	chunker   chunker.Chunker
	eventLog  bool
}

var (
	syncID = protocol.ID("/ferry/sync/1.0.0")
)

func NewNode(
	ctx context.Context,
	privKey crypto.PrivKey,
	pm *peers.PeerManager,
	eventChan chan types.Event,
	interval int, log *log.Logger, sqliteDB *sqlite.DB,
	chunker chunker.Chunker) (*Node, error) {
	connmgr, err := connmgr.NewConnManager(
		100,
		400,
		connmgr.WithGracePeriod(time.Minute),
	)

	if err != nil {
		return nil, err
	}

	node, err := libp2p.New(
		libp2p.Transport(tcp.NewTCPTransport),
		libp2p.Security(libp2ptls.ID, libp2ptls.New),
		libp2p.ListenAddrStrings("/ip4/0.0.0.0/tcp/0"),
		libp2p.Identity(privKey),
		libp2p.ConnectionManager(connmgr),
		libp2p.NATPortMap(),
		libp2p.EnableNATService(),
	)

	if err != nil {
		return nil, err
	}

	n := &Node{
		ctx:       ctx,
		node:      node,
		pm:        pm,
		eventChan: eventChan,
		ticker:    time.NewTicker(time.Duration(interval) * time.Second),
		log:       log,
		sqliteDB:  sqliteDB,
		chunker:   chunker,
		eventLog:  os.Getenv("FERRY_EVENT_LOG") == "1" || strings.EqualFold(os.Getenv("FERRY_EVENT_LOG"), "true"),
	}

	node.SetStreamHandler(syncID, func(stream network.Stream) {
		handleStream(stream, chunker, pm, sqliteDB, log)
	})
	return n, nil
}

func (n *Node) Close() error {
	return n.node.Close()
}

func (n *Node) GetAddr() string {
	if len(n.node.Addrs()) > 1 {
		return n.node.Addrs()[1].String()
	}
	return n.node.Addrs()[0].String()
}

func (n *Node) GetAddrsAndPort() []string {
	addrs := strings.Split(n.GetAddr(), "/")
	return []string{addrs[2], addrs[4]}
}

func (n *Node) GetID() string {
	return n.node.ID().String()
}

func (n *Node) GetConnectedPeers() chan peer.ID {
	peerIDChan := make(chan peer.ID)
	n.node.Network().Notify(&network.NotifyBundle{
		ConnectedF: func(n network.Network, c network.Conn) {
			peerIDChan <- c.RemotePeer()
		},
	})
	defer close(peerIDChan)
	return peerIDChan
}

// after a interval try to connect to other peers (curr peer has contact with)
func (n *Node) Start() {
	go func() {
		for {
			select {
			case <-n.ctx.Done():
				return
			case event, ok := <-n.eventChan:
				if !ok {
					return
				}
				n.logEvent("local op=%s path=%q isDir=%v group=%s", event.Op, event.Path, event.IsDir, event.GroupID)
				err := n.checkFileAndWriteData(n.ctx, event)
				if err != nil {
					n.logEvent("local handle error path=%q err=%v", event.Path, err)
					continue
				}
			}
		}
	}()

	go func() {
		defer n.ticker.Stop()
		for {
			select {
			case <-n.ctx.Done():
				n.log.Println("[SYNC] node stopped")
				return
			case <-n.ticker.C:
				n.ConnectToPeers(n.pm.GetPeersToConnect())
			}
		}
	}()
}

func (n *Node) ConnectToPeers(peersToConnect []types.PeerLocal) {
	for _, p := range peersToConnect {
		if p.Peer.ID == "" || p.Peer.ID == n.node.ID().String() {
			continue
		}
		if _, err := n.pm.GetPeersConn(p.Peer.ID); err == nil {
			// A stream is already registered for this peer.
			continue
		}
		peerAddr := fmt.Sprintf("/ip4/%s/tcp/%d/p2p/%s", p.Peer.Address, p.Peer.Port, p.Peer.ID)
		peerInfo, err := peer.AddrInfoFromString(peerAddr)
		if err != nil {
			n.log.Printf("Error creating peer info: %v", err)
			continue
		}
		n.node.Peerstore().AddAddrs(
			peerInfo.ID,
			peerInfo.Addrs,
			time.Hour,
		)

		s, err := n.node.NewStream(n.ctx, peerInfo.ID, syncID)
		if err != nil {
			n.log.Printf("Error connecting to peer: %v", err)
			continue
		}
		n.log.Printf("[SYNC] established connection to %s", p.Peer.Name)

		rw := bufio.NewReadWriter(bufio.NewReader(s), bufio.NewWriter(s))
		n.pm.UpdatePeerConn(p.Peer.ID, rw)

		go readData(rw, n.chunker, n.pm, n.sqliteDB, n.log)

	}
}

func handleStream(s network.Stream, chunker chunker.Chunker, pm *peers.PeerManager, sqliteDB *sqlite.DB, l *log.Logger) {
	rw := bufio.NewReadWriter(bufio.NewReader(s), bufio.NewWriter(s))

	go readData(rw, chunker, pm, sqliteDB, l)
}

func (n *Node) logEvent(format string, args ...any) {
	if !n.eventLog {
		return
	}
	n.log.Printf("[EVENT] "+format, args...)
}

func resolveLocalDir(pm *peers.PeerManager, msg Message) string {
	currPeerID, err := pm.GetPeerId()
	if err == nil && currPeerID != "" && msg.GroupID != "" {
		if groupPeers, ok := pm.GetGroupPeers(msg.GroupID); ok {
			if dir := groupPeers[currPeerID].DirPath; dir != "" {
				return dir
			}
		}
		if dirs, err := config.GetLocalDirs(currPeerID); err == nil {
			if dir := dirs[msg.GroupID]; dir != "" {
				return dir
			}
		}
	}
	return msg.LocalDir
}

func readData(rw *bufio.ReadWriter, chunker chunker.Chunker, pm *peers.PeerManager, sqliteDB *sqlite.DB, l *log.Logger) {
	buf := make([]byte, chunker.ChunkLen*1024)
	for {
		n, err := rw.Read(buf)
		if err != nil {
			l.Printf("[SYNC] read stream closed: %v", err)
			return
		}
		var msg Message
		if err := json.Unmarshal(buf[:n], &msg); err != nil {
			l.Printf("[SYNC] parse message error: %v", err)
			return
		}
		localDir := resolveLocalDir(pm, msg)
		if localDir == "" {
			l.Printf("[SYNC] skipping chunk for group %q: local directory not configured", msg.GroupID)
			continue
		}
		absPath := filepath.Join(localDir, filepath.FromSlash(msg.FilePath))
		normalizedPath := filepath.ToSlash(absPath)

		if msg.Type.Has(types.EventCreate) || msg.Type.Has(types.EventModified) {
			if msg.IsDir {
				err := os.MkdirAll(absPath, 0755)
				if err != nil {
					continue
				}
			} else {
				if err := chunker.WriteChunk(absPath, msg.Index, msg.Data); err != nil {
					l.Printf("[SYNC] write chunk error (%s): %v", msg.FilePath, err)
					continue
				}
				// this is done to update the updated file and chunks on another peer
				if sqliteDB != nil {
					if fileHash, err := chunker.HashFile(absPath); err == nil {
						if chunks, err := chunker.ChunkFile(absPath); err == nil {
							_ = sqliteDB.UpdateChunks(context.Background(), normalizedPath, fileHash, chunks)
						}
					}
				}
			}
		}

		if msg.Type.Has(types.EventRemove) {
			if msg.IsDir {
				if sqliteDB != nil {
					// now need to remove dir files chunks and all from sqlite
					err := sqliteDB.RemoveNestedFileAndChunks(context.Background(), normalizedPath)
					if err != nil {
						continue
					}
					err = os.RemoveAll(absPath)
					if err != nil {
						continue
					}
				}
			} else {
				if sqliteDB != nil {
					err = sqliteDB.RemoveFileAndChunks(context.Background(), normalizedPath)
					if err != nil {
						continue
					}
					err := os.Remove(absPath)
					if err != nil {
						continue
					}
				}
			}
		}

	}

}

type Message struct {
	Index    uint32
	Data     []byte
	GroupID  string
	FilePath string //relative
	LocalDir string
	Type     types.EventType
	IsDir    bool
}

// this will write data to every peer of a group id
func (n *Node) WriteData(groupID string, msg Message) {
	peerMap, ok := n.pm.GetGroupPeers(groupID)
	if !ok {
		n.log.Printf("[SYNC] no peers found for group %s", groupID)
		return
	}
	for peerID := range peerMap {
		if peerID == n.node.ID().String() {
			continue
		}
		rw, err := n.pm.GetPeersConn(peerID)
		if err != nil {
			n.log.Printf("[SYNC] no active connection for peer %s: %v", peerID, err)
			continue
		}
		localDir := peerMap[peerID].DirPath
		data, err := json.Marshal(Message{
			Index:    msg.Index,
			Data:     msg.Data,
			GroupID:  msg.GroupID,
			FilePath: msg.FilePath,
			Type:     msg.Type,
			IsDir:    msg.IsDir,
			LocalDir: localDir,
		})
		if err != nil {
			n.log.Printf("[SYNC] marshal message error: %v", err)
			continue
		}
		if _, err := rw.Write(data); err != nil {
			n.log.Printf("[SYNC] write error to peer %s: %v", peerID, err)
			continue
		}

		if err := rw.Flush(); err != nil {
			n.log.Printf("[SYNC] flush error to peer %s: %v", peerID, err)
			continue
		}
	}
}

var (
	ErrChunksEncoding = errors.New("chunks length error")
)

func (n *Node) checkFileAndWriteData(ctx context.Context, event types.Event) error {
	// here the event.Path is a relative path wrt the local dir
	// we need absolute path
	n.log.Printf("EVENT %+v", event)
	filePath := filepath.Join(event.RootDir, filepath.FromSlash(event.Path))
	normalizedPath := filepath.ToSlash(filePath)
	if event.Op.Has(types.EventModified) || event.Op.Has(types.EventCreate) {
		if event.IsDir {
			n.log.Printf("[SYNC] Directory created: %s", filePath)
			n.WriteData(event.GroupID, Message{
				Index:    0,
				Data:     nil,
				GroupID:  event.GroupID,
				FilePath: event.Path,
				Type:     types.EventCreate,
				IsDir:    event.IsDir,
			})
		} else {
			n.log.Printf("[SYNC] file modified or created: %s", filePath)
			fileHash, err := n.chunker.HashFile(filePath)
			if err != nil {
				return err
			}
			chunks, err := n.chunker.ChunkFile(filePath)
			if err != nil {
				return err
			}
			oldChunks, err := n.sqliteDB.GetChunks(ctx, normalizedPath)
			if err != nil {
				if !errors.Is(err, sql.ErrNoRows) {
					return err
				}
				oldChunks = nil
			}

			oldChunksByIndex := make(map[uint32]types.Chunk, len(oldChunks))
			for _, oldChunk := range oldChunks {
				oldChunksByIndex[oldChunk.Index] = oldChunk
			}
			var chunksIndexModified []uint32
			for _, newChunk := range chunks {
				oldChunk, exists := oldChunksByIndex[newChunk.Index]
				if !exists || !bytes.Equal(oldChunk.Hash[:], newChunk.Hash[:]) {
					chunksIndexModified = append(chunksIndexModified, newChunk.Index)
				}
			}

			chunksModified := make([]Message, 0, len(chunksIndexModified))
			for _, index := range chunksIndexModified {
				chunkData, err := n.chunker.ReadChunk(index, filePath)
				if err != nil {
					continue
				}
				chunksModified = append(chunksModified, Message{
					Index:    index,
					Data:     chunkData,
					GroupID:  event.GroupID,
					FilePath: event.Path, // here this is relative path
					Type:     event.Op,
					IsDir:    false,
				})
			}
			grpID := event.GroupID
			for _, msg := range chunksModified {
				n.WriteData(grpID, msg)
			}
			err = n.sqliteDB.UpdateChunks(ctx, normalizedPath, fileHash, chunks)
			if err != nil {
				return err
			}
		}
	}

	if event.Op.Has(types.EventRemove) {
		// (one check to remove dir , as dir doesnt have chunks stored so
		// either this sqlite will not work for that but it can return error
		// so we have to check isDir )
		// have to remove file from file manifests
		// and chunks and send a event to remove the file
		if event.IsDir {
			// here normalizedFilePath is dir path
			err := n.sqliteDB.RemoveNestedFileAndChunks(n.ctx, normalizedPath)
			if err != nil {
				return err
			}
		} else {
			err := n.sqliteDB.RemoveFileAndChunks(n.ctx, normalizedPath)
			if err != nil {
				return err
			}
		}
		n.WriteData(event.GroupID, Message{
			Index:    0,
			Data:     nil,
			GroupID:  event.GroupID,
			FilePath: event.Path,
			Type:     types.EventRemove,
			IsDir:    event.IsDir,
		})
		n.log.Printf("[SYNC] file removed: %s", event.Path)
	}

	return nil
}
