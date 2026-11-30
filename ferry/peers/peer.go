package peers

import (
	// "encoding/json"
	"bufio"
	"errors"
	"sync"
	"time"

	"github.com/uddinArsalan/ferry/types"
	"github.com/uddinArsalan/ferry/utils"
)

// nested locking might be here which may cause deadlock
var (
	ErrGrpNotFound  = errors.New("no group found with provided group id")
	ErrNoConn       = errors.New("no connection found")
	ErrPeerNotFound = errors.New("peer not found")
)

type PeerManager struct {
	mu            sync.RWMutex
	currPeerId    string
	peers         map[string]*types.Peer         // peerID -> peer detail
	groups        map[string]*types.SyncGroup    // syncID/grpId -> group
	peersGroupMap map[string]map[string]struct{} // peerId -> set of syncIds/groupIds
	connMap       map[string]*bufio.ReadWriter   // map of peer id to its map of connections with other peers
}

func NewPeerManager() (*PeerManager, error) {
	currPeerId, err := utils.GetPeerId()
	if err != nil {
		return nil, err
	}
	return &PeerManager{
		currPeerId:    currPeerId,
		peers:         make(map[string]*types.Peer),
		peersGroupMap: make(map[string]map[string]struct{}),
		groups:        make(map[string]*types.SyncGroup),
		connMap:       make(map[string]*bufio.ReadWriter),
	}, nil
}

func (p *PeerManager) SetPeerId(peerId string) {
	p.currPeerId = peerId
}

func (p *PeerManager) GetPeerId() (string, error) {
	return p.currPeerId, nil
}

func (p *PeerManager) AddPeer(peerId, name, address string, port uint32) {
	p.SetPeerId(peerId)
	peer := types.Peer{
		ID:        peerId,
		Name:      name,
		Address:   address,
		Port:      port,
		LastSeen:  time.Now(),
		Connected: false,
	}
	p.mu.Lock()
	p.peers[peerId] = &peer
	p.mu.Unlock()
}

func (p *PeerManager) GetPeerDetail(peerId string) (*types.Peer, bool) {
	p.mu.RLock()
	defer p.mu.RUnlock()
	peer, ok := p.peers[peerId]
	if !ok {
		return nil, false
	}
	return peer, true
}

func (p *PeerManager) GetGroup(groupID string) (*types.SyncGroup, bool) {
	p.mu.RLock()
	defer p.mu.RUnlock()
	group, ok := p.groups[groupID]
	if !ok {
		return nil, false
	}
	return group, true
}

func (p *PeerManager) GetGroupPeers(groupID string) (map[string]types.PeerLocal, bool) {
	p.mu.RLock()
	defer p.mu.RUnlock()
	group, ok := p.GetGroup(groupID)
	if !ok {
		return nil, false
	}
	return group.Peers, true
}

func (p *PeerManager) UpdatePeerGroup(peersGroupMap map[string]map[string]struct{}) {
	p.mu.Lock()
	p.peersGroupMap = peersGroupMap
	p.mu.Unlock()
}

func (p *PeerManager) UpdateGroups(groups map[string]*types.SyncGroup) {
	p.mu.Lock()
	p.groups = groups
	p.mu.Unlock()
}

func (p *PeerManager) AddPeerToGroup(peerID string, groupID, localDir string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	group, ok := p.groups[groupID]
	if !ok {
		return ErrGrpNotFound
	}
	peer, ok := p.peers[peerID]
	if !ok {
		return ErrPeerNotFound
	}
	group.Peers[peer.ID] = types.PeerLocal{
		Peer:    *peer,
		DirPath: localDir,
	}
	_, ok = p.peersGroupMap[peer.ID]
	if !ok {
		p.peersGroupMap[peer.ID] = map[string]struct{}{}
	}
	p.peersGroupMap[peer.ID][groupID] = struct{}{}
	return nil
}

// UpdateGroupPeerConfig sets the local directory for this peer in an already
// synchronized group snapshot.
func (p *PeerManager) UpdateGroupPeerConfig(groupID string, localDir string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	syncGroup, ok := p.groups[groupID]
	if !ok {
		return ErrGrpNotFound
	}
	localPeer, ok := syncGroup.Peers[p.currPeerId]
	if !ok {
		return ErrPeerNotFound
	}
	localPeer.DirPath = localDir
	syncGroup.Peers[p.currPeerId] = localPeer
	return nil
}

func (p *PeerManager) AddGroup(groupID, name string) {
	p.mu.Lock()
	p.groups[groupID] = &types.SyncGroup{
		GroupID: groupID,
		Name:    name,
		Peers:   map[string]types.PeerLocal{},
	}
	p.mu.Unlock()
}

func (p *PeerManager) RemovePeerFromAllGroups(peerId string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for groupID := range p.groups {
		_, ok := p.groups[groupID].Peers[peerId]
		if ok {
			delete(p.groups[groupID].Peers, peerId)
		}
	}
	delete(p.peersGroupMap, peerId)
}

func (p *PeerManager) RemovePeerFromGroup(peerId string, groupID string) error {
	// _, ok := p.GetPeerDetail(peerId)
	// if !ok {
	// 	return ErrPeerNotFound
	// }
	_, ok := p.GetGroup(groupID)
	if !ok {
		return ErrGrpNotFound
	}
	p.mu.Lock()
	delete(p.peersGroupMap[peerId], groupID)
	delete(p.groups[groupID].Peers, peerId)
	p.mu.Unlock()
	return nil
}

func (p *PeerManager) GetPeersToConnect() []types.PeerLocal {
	p.mu.RLock()
	defer p.mu.RUnlock()
	peersArr := make([]types.PeerLocal, 0)
	if p.currPeerId == "" {
		return peersArr
	}
	seen := make(map[string]struct{})
	for groupID := range p.peersGroupMap[p.currPeerId] {
		group, ok := p.groups[groupID]
		if !ok {
			continue
		}
		for peerID, peer := range group.Peers {
			if peerID == p.currPeerId {
				continue
			}
			if _, ok := seen[peerID]; ok {
				continue
			}
			seen[peerID] = struct{}{}
			peersArr = append(peersArr, peer)
		}

	}
	return peersArr
}

// func (p *PeerManager) SendToAllPeersOfGroup(eventChan chan types.Event) {
// 	p.mu.Lock()
// 	defer p.mu.Unlock()
// 	currPeerId := p.GetPeerId()
// 	for event := range eventChan {
// 		// need something else here
// 		data, err := json.Marshal(event)
// 		if err != nil {
// 			continue
// 		}
// 		for _, peerId := range p.GetPeersToConnect() {
// 			p.connMap[currPeerId][peerId].Write(data)
// 		}
// 	}
// }

func (p *PeerManager) GetPeersConn(peerId string) (*bufio.ReadWriter, error) {
	currPeerId := p.currPeerId
	if currPeerId == "" {
		return nil, ErrPeerNotFound
	}
	p.mu.RLock()
	defer p.mu.RUnlock()
	sm, ok := p.connMap[peerId]
	if !ok {
		return nil, ErrNoConn
	}
	return sm, nil
}

func (p *PeerManager) UpdatePeerConn(peer2 string, stream *bufio.ReadWriter) {
	p.mu.Lock()
	p.connMap[peer2] = stream
	p.mu.Unlock()
}

// when a peer init we have to define a peer id local, and it will start listening for conn
// if a peer gets added to a group , g1 how a curr peer knows there is some new peer and we have
// to make a new conn with it, so registry helps here , we have to basically for each group get peers
// and prepare a local map and all
// second a peer init is waiting for a conn , so other peer has to either dial or this peer to all
// other peers what we can do the above each group a curr peer is part of get the member per group
// it will help in generating the new peers curr peer to conn to once conn is established
// so it has to be done in also in background and may be in init only after server start
// we store in conn map
// and then for sync for a grp id for curr peer sync all members by writing data for now say. peer id or some thing
