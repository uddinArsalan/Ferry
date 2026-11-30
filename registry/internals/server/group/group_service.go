package group_service

import (
	"context"
	"log"

	gengroup "github.com/uddinArsalan/ferry-proto/group"
	genpeer "github.com/uddinArsalan/ferry-proto/peer"
	"github.com/uddinArsalan/ferry-registry/interceptor"
	"github.com/uddinArsalan/ferry-registry/internals/domain"
	"github.com/uddinArsalan/ferry-registry/internals/repository"
	auth_service "github.com/uddinArsalan/ferry-registry/internals/server/auth"
	peer_service "github.com/uddinArsalan/ferry-registry/internals/server/peer"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/emptypb"
	"google.golang.org/protobuf/types/known/timestamppb"
)

var (
	ErrGroupNotFound     = status.Error(codes.NotFound, "group not found")
	ErrPeerGroupNotFound = status.Error(codes.NotFound, "peer not found in the group")
	ErrPeerGroupFound    = status.Error(codes.AlreadyExists, "peer already exists in this group already")
	ErrPeerNotAuthorised = status.Error(codes.PermissionDenied, "peer is not authorized or not have enough permission to do this")
	ErrPeerNotUser       = status.Error(codes.PermissionDenied, "peer does not belong to user")
)

type GroupServer struct {
	groupRepo *repository.GroupRepository
	peerRepo  *repository.PeerRepository
	gengroup.UnimplementedGroupServiceServer
}

func NewGroupServer(groupRepo *repository.GroupRepository, peerRepo *repository.PeerRepository) *GroupServer {
	return &GroupServer{
		peerRepo:  peerRepo,
		groupRepo: groupRepo,
	}
}

func (g *GroupServer) CreateGroup(ctx context.Context, req *gengroup.CreateGroupRequest) (*gengroup.GroupID, error) {
	userID, ok := interceptor.GetUserIDFromContext(ctx)
	if !ok {
		return nil, auth_service.ErrUnauthenticated
	}
	groupID, err := g.groupRepo.CreateGroup(ctx, req.GroupId, req.Name, userID)
	if err != nil {
		return nil, err
	}
	return &gengroup.GroupID{
		Id: groupID,
	}, nil
}

// we will pass only current peer id in req
// this will fetch groups for current peer
func (g *GroupServer) GetGroupsForPeer(ctx context.Context, req *genpeer.GetPeerRequest) (*gengroup.Groups, error) {
	groups, err := g.groupRepo.GetGroupsForPeer(ctx, req.PeerId)
	if err != nil {
		log.Printf("Error retrieving groups for peer %v: %v", req.PeerId, err)
		return nil, err
	}
	if groups == nil {
		log.Println("No groups found for this peer")
		return nil, ErrGroupNotFound
	}
	var groupList []*gengroup.Group
	for _, group := range groups {
		groupList = append(groupList, &gengroup.Group{
			Id:        group.ID,
			GroupId:   group.GroupID,
			Name:      group.Name,
			UserId:    group.UserID,
			CreatedAt: timestamppb.New(group.CreatedAt),
		})
	}
	return &gengroup.Groups{
		Groups: groupList,
	}, nil
}

// get groups for current user
func (g *GroupServer) GetGroups(ctx context.Context, void *emptypb.Empty) (*gengroup.Groups, error) {
	userID, ok := interceptor.GetUserIDFromContext(ctx)
	if !ok {
		return nil, interceptor.ErrUnauthenticated
	}
	groups, err := g.groupRepo.GetGroupsForUser(ctx, userID)
	if err != nil {
		log.Printf("Error retrieving groups for user %d: %v", userID, err)
		return nil, err
	}
	var groupList []*gengroup.Group
	for _, group := range groups {
		groupList = append(groupList, &gengroup.Group{
			Id:        group.ID,
			GroupId:   group.GroupID,
			Name:      group.Name,
			UserId:    group.UserID,
			CreatedAt: timestamppb.New(group.CreatedAt),
		})
	}
	return &gengroup.Groups{
		Groups: groupList,
	}, nil
}

// user can provide any group id even those it doesnt belong to
// we should not believe on what ids pass from cli
// so a authorization mechanism should be in every rpc where we pass some
// id
func (g *GroupServer) GetGroup(ctx context.Context, req *gengroup.GetGroupRequest) (*gengroup.Group, error) {
	userID, ok := interceptor.GetUserIDFromContext(ctx)
	if !ok {
		return nil, interceptor.ErrUnauthenticated
	}
	group, err := g.groupRepo.GetGroupByGrpIDForUser(ctx, userID, req.GroupId)
	if err != nil {
		return nil, err
	}
	if group == nil {
		return nil, status.Error(codes.NotFound, "Group not found")
	}
	return &gengroup.Group{
		Id:        group.ID,
		GroupId:   group.GroupID,
		Name:      group.Name,
		UserId:    group.UserID,
		CreatedAt: timestamppb.New(group.CreatedAt),
	}, nil
}

func (g *GroupServer) CreateGroupPeerMembership(
	ctx context.Context,
	req *gengroup.CreateGroupPeerMembershipRequest,
) (*emptypb.Empty, error) {
	if err := g.groupRepo.CreateGroupPeerMembership(ctx,
		req.PeerId,
		req.GroupId,
		domain.PeerRole(req.Role)); err != nil {
		return nil, err
	}
	return nil, nil
}

func (g *GroupServer) GetGroupPeerMembership(
	ctx context.Context,
	req *gengroup.GetGroupPeerMembershipRequest,
) (*gengroup.GetGroupPeerMembershipResponse, error) {
	mem, err := g.groupRepo.GetGroupPeerMembership(ctx,
		req.PeerId,
		req.GroupId)
	if err != nil {
		return nil, err
	}
	return &gengroup.GetGroupPeerMembershipResponse{
		PeerId:   mem.PeerID,
		GroupId:  mem.GroupID,
		Role:     gengroup.PeerRole(mem.Role),
		JoinedAt: timestamppb.New(mem.JoinedAt),
	}, nil
}

func (g *GroupServer) validateInvite(
	ctx context.Context,
	req *gengroup.CreateJoin) (string, error) {
	mem, err := g.groupRepo.GetGroupPeerMembership(ctx, req.SenderPeerId, req.GroupId)
	if err != nil {
		return "", err
	}
	// sender peer is not even a part of a group
	if mem == nil {
		return "", ErrPeerGroupNotFound
	}
	if mem.Role != domain.PeerRole(gengroup.PeerRole_ADMIN) && mem.Role != domain.PeerRole(gengroup.PeerRole_OWNER) {
		return "", ErrPeerNotAuthorised
	}

	// check if peer exists
	peer, err := g.peerRepo.GetPeerByPeerID(ctx, req.RecipientPeerId)
	if err != nil {
		return "", err
	}
	if peer == nil {
		return "", peer_service.ErrPeerNotFound
	}

	// check group exists
	group, err := g.groupRepo.GetGroupByGrpID(ctx, req.GroupId)
	if err != nil {
		return "", err
	}
	if group == nil {
		return "", ErrGroupNotFound
	}

	// check if peer already exists in group
	mem, err = g.groupRepo.GetGroupPeerMembership(ctx, peer.PeerID, group.GroupID)
	if err != nil {
		return "", err
	}
	if mem != nil {
		return "", ErrPeerGroupFound
	}
	return peer.PeerID, nil
}

func (g *GroupServer) validateJoinRequest(
	ctx context.Context,
	req *gengroup.CreateJoin) (string, error) {
	// check group exists
	group, err := g.groupRepo.GetGroupByGrpID(ctx, req.GroupId)
	if err != nil {
		return "", err
	}
	if group == nil {
		return "", ErrGroupNotFound
	}

	// check if peer sending join req to group already a part of group or not
	mem, err := g.groupRepo.GetGroupPeerMembership(ctx, req.SenderPeerId, group.GroupID)
	if err != nil {
		return "", err
	}
	if mem != nil {
		return "", ErrPeerGroupFound
	}

	recipientPeerID, err := g.groupRepo.GetGroupRolePeerID(ctx, domain.OWNER, group.GroupID)
	if err != nil {
		return "", err
	}
	return recipientPeerID, nil
}

// create join request (invite/join) for a particular group from
// sender peer to a recipient peer
func (g *GroupServer) CreateJoinRequest(
	ctx context.Context,
	req *gengroup.CreateJoin,
) (*emptypb.Empty, error) {
	userID, ok := interceptor.GetUserIDFromContext(ctx)
	if !ok {
		return nil, interceptor.ErrUnauthenticated
	}
	sender, err := g.peerRepo.GetPeerByPeerUserID(ctx, userID, req.SenderPeerId)
	if err != nil {
		return nil, err
	}
	if sender == nil {
		return nil, ErrPeerNotUser
	}
	var (
		recipientPeerID string
	)
	switch domain.JoinType(req.Type) {
	case domain.INVITE:
		recipientPeerID, err = g.validateInvite(ctx, req)
	case domain.JOIN_REQUEST:
		recipientPeerID, err = g.validateJoinRequest(ctx, req)
		if err != nil {
			return nil, err
		}
	default:
		return nil, status.Error(codes.InvalidArgument, "invalid request type")
	}
	if err != nil {
		return nil, err
	}
	err = g.groupRepo.CreateJoinRequest(ctx,
		req.GroupId,
		req.SenderPeerId,
		recipientPeerID,
		domain.JoinType(req.Type),
	)
	return nil, err
}

// get join/membership request (invite/join)
func (g *GroupServer) GetJoinRequest(
	ctx context.Context,
	req *gengroup.GetJoinReq,
) (*gengroup.GetJoinRequestResponse, error) {
	j, err := g.groupRepo.GetJoinRequest(ctx, req.RequestId)
	if err != nil {
		return nil, err
	}
	return &gengroup.GetJoinRequestResponse{
		RequestId:         j.RequestID,
		GroupId:           j.GroupID,
		GroupName:         j.GroupName,
		Type:              gengroup.JoinType(j.JoinType),
		SenderPeerId:      j.SenderPeerID,
		SenderPeerName:    j.SenderPeerName,
		RecipientPeerId:   j.RecipientPeerID,
		RecipientPeerName: j.RecipientPeerName,
		Status:            gengroup.INVITE_STATUS(j.JoinStatus),
	}, nil
}

// update status
func (g *GroupServer) UpdateJoinRequestStatus(
	ctx context.Context,
	req *gengroup.UpdateJoin,
) (*emptypb.Empty, error) {
	if err := g.groupRepo.UpdateJoinRequestStatus(
		ctx,
		req.RequestId,
		domain.JoinStatus(req.Status),
	); err != nil {
		return nil, err
	}
	return nil, nil
}

// get all pending invites for a peer (accross all groups from each group owner)
func (g *GroupServer) GetAllPendingInvites(
	ctx context.Context,
	req *gengroup.GetAllPendingRequest,
) (*gengroup.PendingInviteResponse, error) {
	pendingInvites, err := g.groupRepo.GetAllPendingInvites(ctx, req.PeerId)
	if err != nil {
		return nil, err
	}
	var pendingInviteRequests []*gengroup.GetInviteRequestResponse
	for _, request := range pendingInvites {
		pendingInviteRequests = append(pendingInviteRequests,
			&gengroup.GetInviteRequestResponse{
				RequestId:         request.RequestID,
				GroupId:           request.GroupID,
				GroupName:         request.GroupName,
				Type:              gengroup.JoinType(request.JoinType),
				SenderPeerId:      request.SenderPeerID,
				SenderPeerName:    request.SenderPeerName,
				RecipientPeerId:   request.RecipientPeerID,
				RecipientPeerName: request.RecipientPeerName,
				Status:            gengroup.INVITE_STATUS(request.JoinStatus),
			})
	}
	return &gengroup.PendingInviteResponse{
		PendingInviteRequests: pendingInviteRequests,
	}, nil
}

func (g *GroupServer) GetAllPendingJoinRequestsBySender(
	ctx context.Context,
	req *gengroup.GetAllPendingRequest,
) (*gengroup.PendingJoinResponse, error) {
	pendingJoins, err := g.groupRepo.GetAllPendingJoinRequestsBySender(ctx, req.PeerId)
	if err != nil {
		return nil, err
	}
	var pendingJoinRequests []*gengroup.GetJoinRequestResponse
	for _, request := range pendingJoins {
		pendingJoinRequests = append(pendingJoinRequests,
			&gengroup.GetJoinRequestResponse{
				RequestId:         request.RequestID,
				GroupId:           request.GroupID,
				GroupName:         request.GroupName,
				Type:              gengroup.JoinType(request.JoinType),
				SenderPeerId:      request.SenderPeerID,
				SenderPeerName:    request.SenderPeerName,
				RecipientPeerId:   request.RecipientPeerID,
				RecipientPeerName: request.RecipientPeerName,
				Status:            gengroup.INVITE_STATUS(request.JoinStatus),
			})
	}
	return &gengroup.PendingJoinResponse{
		PendingJoinRequests: pendingJoinRequests,
	}, nil
}

func (g *GroupServer) GetAllPendingJoinRequestsForOwner(
	ctx context.Context,
	req *gengroup.GetAllPendingRequest,
) (*gengroup.PendingJoinResponse, error) {
	pendingJoins, err := g.groupRepo.GetAllPendingJoinRequestsForOwner(ctx, req.PeerId)
	if err != nil {
		return nil, err
	}
	var pendingJoinRequests []*gengroup.GetJoinRequestResponse
	for _, request := range pendingJoins {
		pendingJoinRequests = append(pendingJoinRequests,
			&gengroup.GetJoinRequestResponse{
				RequestId:         request.RequestID,
				GroupId:           request.GroupID,
				GroupName:         request.GroupName,
				Type:              gengroup.JoinType(request.JoinType),
				SenderPeerId:      request.SenderPeerID,
				SenderPeerName:    request.SenderPeerName,
				RecipientPeerId:   request.RecipientPeerID,
				RecipientPeerName: request.RecipientPeerName,
				Status:            gengroup.INVITE_STATUS(request.JoinStatus),
			})
	}
	return &gengroup.PendingJoinResponse{
		PendingJoinRequests: pendingJoinRequests,
	}, nil
}

func (g *GroupServer) GetGroupPendingInvite(
	ctx context.Context,
	req *gengroup.GetGroupPendingRequest,
) (*gengroup.GetInviteRequestResponse, error) {
	pendingGroupRequest, err := g.groupRepo.GetGroupPendingInvite(
		ctx,
		req.PeerId,
		req.GroupId)
	if err != nil {
		return nil, err
	}
	return &gengroup.GetInviteRequestResponse{
		RequestId:         pendingGroupRequest.RequestID,
		GroupId:           pendingGroupRequest.GroupID,
		GroupName:         pendingGroupRequest.GroupName,
		SenderPeerId:      pendingGroupRequest.SenderPeerID,
		SenderPeerName:    pendingGroupRequest.SenderPeerName,
		RecipientPeerId:   pendingGroupRequest.RecipientPeerID,
		RecipientPeerName: pendingGroupRequest.RecipientPeerName,
		Type:              gengroup.JoinType(pendingGroupRequest.JoinType),
		Status:            gengroup.INVITE_STATUS(pendingGroupRequest.JoinStatus),
	}, nil
}

func (g *GroupServer) GetGroupPendingJoinRequestsBySender(
	ctx context.Context,
	req *gengroup.GetGroupPendingRequest,
) (*gengroup.GetJoinRequestResponse, error) {
	pendingGroupRequest, err := g.groupRepo.GetGroupPendingJoinRequestsBySender(
		ctx,
		req.PeerId,
		req.GroupId)
	if err != nil {
		return nil, err
	}
	return &gengroup.GetJoinRequestResponse{
		RequestId:         pendingGroupRequest.RequestID,
		GroupId:           pendingGroupRequest.GroupID,
		GroupName:         pendingGroupRequest.GroupName,
		SenderPeerId:      pendingGroupRequest.SenderPeerID,
		SenderPeerName:    pendingGroupRequest.SenderPeerName,
		RecipientPeerId:   pendingGroupRequest.RecipientPeerID,
		RecipientPeerName: pendingGroupRequest.RecipientPeerName,
		Type:              gengroup.JoinType(pendingGroupRequest.JoinType),
		Status:            gengroup.INVITE_STATUS(pendingGroupRequest.JoinStatus),
	}, nil
}

func (g *GroupServer) GetGroupPendingJoinRequestsForOwner(
	ctx context.Context,
	req *gengroup.GetGroupPendingRequest,
) (*gengroup.PendingJoinResponse, error) {
	pendingJoins, err := g.groupRepo.GetGroupPendingJoinRequestsForOwner(
		ctx,
		req.PeerId,
		req.GroupId)
	if err != nil {
		return nil, err
	}
	var pendingJoinRequests []*gengroup.GetJoinRequestResponse
	for _, request := range pendingJoins {
		pendingJoinRequests = append(pendingJoinRequests,
			&gengroup.GetJoinRequestResponse{
				RequestId:         request.RequestID,
				GroupId:           request.GroupID,
				GroupName:         request.GroupName,
				Type:              gengroup.JoinType(request.JoinType),
				SenderPeerId:      request.SenderPeerID,
				SenderPeerName:    request.SenderPeerName,
				RecipientPeerId:   request.RecipientPeerID,
				RecipientPeerName: request.RecipientPeerName,
				Status:            gengroup.INVITE_STATUS(request.JoinStatus),
			})
	}
	return &gengroup.PendingJoinResponse{
		PendingJoinRequests: pendingJoinRequests,
	}, nil
}

func (g *GroupServer) GetGroupOwnerPeerID(
	ctx context.Context,
	req *gengroup.GetGroupRequest) (*genpeer.GetPeerResponse, error) {
	peerID, err := g.groupRepo.GetGroupRolePeerID(ctx, domain.OWNER, req.GroupId)
	if err != nil {
		return nil, err
	}
	return &genpeer.GetPeerResponse{
		PeerId: peerID,
	}, nil
}

// returns current snapshot of peer and its group (along with each group peers)
func (g *GroupServer) GetPeerSyncSnapshot(
	ctx context.Context,
	req *genpeer.GetPeerRequest) (*gengroup.SnapshotResponse, error) {
	groupWithPeers, err := g.groupRepo.GetPeerSyncSnapshot(ctx, req.PeerId)
	if err != nil {
		return nil, err
	}
	groups := make([]*gengroup.GroupWithPeers, 0)
	for i, group := range groupWithPeers {
		groups = append(groups, &gengroup.GroupWithPeers{
			Id:        group.Id,
			GroupId:   group.GroupId,
			Name:      group.Name,
			CreatedAt: timestamppb.New(group.CreatedAt),
			Peer:      make([]*genpeer.Peer, 0),
		})

		for _, peer := range group.Peers {
			groups[i].Peer = append(groups[i].Peer, &genpeer.Peer{
				Id:       peer.ID,
				Name:     peer.Name,
				Address:  peer.Address,
				Port:     peer.Port,
				PeerId:   peer.PeerID,
				LastSeen: timestamppb.New(peer.LastSeen)})
		}

	}
	return &gengroup.SnapshotResponse{
		PeerId: req.PeerId,
		Groups: groups,
	}, nil
}
