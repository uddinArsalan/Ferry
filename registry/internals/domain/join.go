package domain

import (
	gengroup "github.com/uddinArsalan/ferry-proto/group"
	"time"
)

type JoinType string

const (
	JOIN_REQUEST JoinType = "JOIN_REQUEST"
	INVITE       JoinType = "INVITE"
)

func (jt *JoinType) ToJoinType() gengroup.JoinType {
	switch *jt {
	case JOIN_REQUEST:
		return gengroup.JoinType_JOIN_REQUEST
	case INVITE:
		return gengroup.JoinType_INVITE
	default:
		return -1
	}
}

type JoinStatus string

const (
	PENDING   JoinStatus = "PENDING"
	ACCEPTED  JoinStatus = "ACCEPTED"
	REJECTED  JoinStatus = "REJECTED"
	CANCELLED JoinStatus = "CANCELLED"
)

func (js *JoinStatus) ToJoinStatus() gengroup.INVITE_STATUS {
	switch *js {
	case PENDING:
		return gengroup.INVITE_STATUS_PENDING
	case ACCEPTED:
		return gengroup.INVITE_STATUS_ACCEPTED
	case REJECTED:
		return gengroup.INVITE_STATUS_REJECTED
	case CANCELLED:
		return gengroup.INVITE_STATUS_CANCELLED
	}
	return -1
}

type JoinRequest struct {
	RequestID         int64
	GroupID           string
	GroupName         string
	SenderPeerID      string
	SenderPeerName    string
	RecipientPeerID   string
	RecipientPeerName string
	JoinType          JoinType
	JoinStatus        JoinStatus
	CreatedAt         time.Time
}
