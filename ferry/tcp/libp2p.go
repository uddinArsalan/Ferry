package tcp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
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

	node.SetStreamHandler(syncID, func(stream network.Stream) {
		handleStream(stream, chunker)
	})
	return &Node{
		ctx:       ctx,
		node:      node,
		pm:        pm,
		eventChan: eventChan,
		ticker:    time.NewTicker(time.Duration(interval) * time.Second),
		log:       log,
		sqliteDB:  sqliteDB,
		chunker:   chunker,
	}, nil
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
				err := n.checkFileAndWriteData(n.ctx, event)
				if err != nil {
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
				log.Println("Node stopped")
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
		log.Printf("Established connection to %v", p.Peer.Name)

		rw := bufio.NewReadWriter(bufio.NewReader(s), bufio.NewWriter(s))
		n.pm.UpdatePeerConn(p.Peer.ID, rw)

		go readData(rw, n.chunker)

	}
}

func handleStream(s network.Stream, chunker chunker.Chunker) {
	rw := bufio.NewReadWriter(bufio.NewReader(s), bufio.NewWriter(s))

	go readData(rw, chunker)
}

func readData(rw *bufio.ReadWriter, chunker chunker.Chunker) {
	buf := make([]byte, chunker.ChunkLen*1024)
	for {
		n, err := rw.Read(buf)
		if err != nil {
			log.Printf("error reading data %v", err)
			return
		}
		var msg Message
		if err := json.Unmarshal(buf[:n], &msg); err != nil {
			log.Printf("error parsing data %v", err)
			return
		}
		absPath := filepath.Join(msg.LocalDir, msg.FilePath)
		if err := chunker.WriteChunk(absPath, msg.Index, msg.Data); err != nil {
			log.Printf("error writing chunk: %v", err)
			continue
		}
		log.Printf("Data readed %s", buf[:n])
	}

}

type Message struct {
	Index    uint32
	Data     []byte
	GroupID  string
	FilePath string //relative
	LocalDir string
}

// this will write data to every peer of a group id
func (n *Node) WriteData(groupID string, msg Message) {
	peerMap, ok := n.pm.GetGroupPeers(groupID)
	if !ok {
		log.Println("No peers found to share data ")
		return
	}
	for peerID := range peerMap {
		fmt.Printf("sending message to peer %v: %+v", peerID, msg)
		rw, err := n.pm.GetPeersConn(peerID)
		if err != nil {
			log.Printf("error getting connection details %v", err)
			continue
		}
		localDir := peerMap[peerID].DirPath
		data, err := json.Marshal(Message{
			Index:    msg.Index,
			Data:     msg.Data,
			GroupID:  msg.GroupID,
			FilePath: msg.FilePath,
			LocalDir: localDir,
		})
		if err != nil {
			log.Printf("invalid message format or error parsing %v", err)
			continue
		}
		if _, err := rw.Write(data); err != nil {
			log.Println("write error:", err)
			continue
		}

		if err := rw.Flush(); err != nil {
			log.Println("flush error:", err)
			continue
		}

		fmt.Println("message sent successfully")
	}
}

var (
	ErrChunksEncoding = errors.New("chunks length error")
)

func (n *Node) checkFileAndWriteData(ctx context.Context, event types.Event) error {
	if event.Op.Has(types.EventModified) {
		// here the event.Path is a relative path wrt the local dir
		// we need absolute path
		filePath := filepath.Join(event.RootDir, filepath.FromSlash(event.Path))
		log.Println("File modified:", filePath)
		fileHash, err := n.chunker.HashFile(filePath)
		if err != nil {
			return err
		}
		chunks, err := n.chunker.ChunkFile(filePath)
		if err != nil {
			return err
		}
		oldChunks, err := n.sqliteDB.GetChunks(ctx, filePath)
		if err != nil {
			return err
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

		chunksModified := make([]Message, len(chunksIndexModified))
		for idx, index := range chunksIndexModified {
			chunkData, err := n.chunker.ReadChunk(index, filePath)
			if err != nil {
				continue
			}
			chunksModified[idx] = Message{
				Index:    index,
				Data:     chunkData,
				FilePath: event.Path, // here this is relative path
			}
		}
		grpID := event.GroupID
		for _, msg := range chunksModified {
			n.WriteData(grpID, msg)
		}

		err = n.sqliteDB.UpdateChunks(ctx, filePath, fileHash, chunks)
		if err != nil {
			return err
		}
	}

	if event.Op.Has(types.EventCreate) {
		log.Println("File created:", event.Path)
	}

	if event.Op.Has(types.EventRemove) {
		log.Println("File removed:", event.Path)
	}

	return nil
}
