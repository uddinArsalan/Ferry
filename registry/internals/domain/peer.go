package domain

import (
	gengroup "github.com/uddinArsalan/ferry-proto/group"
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

type PeerRole string

const (
	OWNER  PeerRole = "OWNER"
	ADMIN  PeerRole = "ADMIN"
	MEMBER PeerRole = "MEMBER"
)

func (pr *PeerRole) ToPeerRole() gengroup.PeerRole {
	switch *pr {
	case OWNER:
		return gengroup.PeerRole_OWNER
	case ADMIN:
		return gengroup.PeerRole_ADMIN
	case MEMBER:
		return gengroup.PeerRole_MEMBER
	default:
		return -1
	}
}

type PeerGroupMembership struct {
	GroupID  int64
	PeerID   int64
	Role     PeerRole
	JoinedAt time.Time
}
