package domain

import (
	"time"
)

type Peer struct {
	ID       int64     `json:"id"`
	PeerID   string    `json:"peer_id"`
	UserID   int64     `json:"user_id"`
	Name     string    `json:"name"`
	Port     uint32    `json:"port"`
	Address  string    `json:"address"`
	LastSeen time.Time `json:"last_seen"`
}

type PeerRole int

const (
	OWNER PeerRole = iota
	ADMIN
	MEMBER
)

var roleMap = map[PeerRole]string{
	OWNER:  "OWNER",
	ADMIN:  "ADMIN",
	MEMBER: "MEMBER",
}

func (r PeerRole) String() string {
	return roleMap[r]
}

type PeerGroupMembership struct {
	GroupID  int64
	PeerID   int64
	Role     PeerRole
	JoinedAt time.Time
}
