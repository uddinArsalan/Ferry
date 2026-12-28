package cli

import (
	"fmt"

	"github.com/uddinArsalan/ferry-proto/group"
	"github.com/uddinArsalan/ferry/config"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func (c *Cli) getAllJoinReqByPeer() error {
	authContext, err := AuthContext()
	if err != nil {
		return err
	}
	currPeerID, err := c.requirePeerID()
	if err != nil {
		return err
	}
	pendingJoinReq, err := c.groupClient.GetAllPendingJoinRequestsBySender(c.ctx, &group.GetAllPendingRequest{
		PeerId: currPeerID,
	}, authContext)
	if err != nil {
		return err
	}
	for _, join := range pendingJoinReq.PendingJoinRequests {
		c.l.Printf("Invite Req: %v\nGroup ID: %v\nGroup Name: %v\nSender Peer Name: %v\nRecipient Peer Name: %v\n\n",
			join.RequestId, join.GroupId, join.GroupName, join.SenderPeerName, join.RecipientPeerName)
	}
	return nil
}

func (c *Cli) getAllJoinReqForPeer() error {
	authContext, err := AuthContext()
	if err != nil {
		return err
	}
	currPeerID, err := c.requirePeerID()
	if err != nil {
		return err
	}
	pendingJoinReq, err := c.groupClient.GetAllPendingJoinRequestsForOwner(c.ctx, &group.GetAllPendingRequest{
		PeerId: currPeerID,
	}, authContext)
	if err != nil {
		return err
	}
	for _, join := range pendingJoinReq.PendingJoinRequests {
		c.l.Printf("Invite Req: %v\nGroup ID: %v\nGroup Name: %v\nSender Peer Name: %v\nRecipient Peer Name: %v\n\n",
			join.RequestId, join.GroupId, join.GroupName, join.SenderPeerName, join.RecipientPeerName)
	}
	return nil
}

func (c *Cli) acceptJoin() error {
	authContext, err := AuthContext()
	if err != nil {
		return err
	}
	requestID, ok := c.requestIDArg(2, "join accept <request_id>")
	if !ok {
		return nil
	}
	currPeerID, err := c.requirePeerID()
	if err != nil {
		return err
	}
	_, err = c.groupClient.GetJoinRequest(c.ctx, &group.GetJoinReq{RequestId: requestID}, authContext)
	if err != nil {
		if status.Code(err) == codes.NotFound {
			c.l.Println("Join request not found.")
			return nil
		}
		return err
	}
	_, err = c.groupClient.RespondToJoinRequest(c.ctx, &group.RespondToJoinReqRequest{
		RequestId: requestID,
		PeerId:    currPeerID,
		Action:    group.Action_ACCEPT,
	}, authContext)
	return err
}

func (c *Cli) rejectJoin() error {
	authContext, err := AuthContext()
	if err != nil {
		return err
	}
	requestID, ok := c.requestIDArg(2, "join reject <request_id>")
	if !ok {
		return nil
	}
	currPeerID, err := c.requirePeerID()
	if err != nil {
		return err
	}
	_, err = c.groupClient.RespondToJoinRequest(c.ctx, &group.RespondToJoinReqRequest{
		RequestId: requestID,
		PeerId:    currPeerID,
		Action:    group.Action_REJECT,
	}, authContext)
	return err
}

func (c *Cli) sendJoinReqToGroup() error {
	authContext, err := AuthContext()
	if err != nil {
		return err
	}
	groupID := c.commandArg(1)
	if groupID == "" {
		c.l.Println("Group ID is required. Usage: join <group_id>")
		return nil
	}
	currPeerID, err := c.requirePeerID()
	if err != nil {
		return err
	}
	_, err = c.groupClient.CreateJoinRequest(c.ctx, &group.CreateJoin{
		GroupId:         groupID,
		Type:            group.JoinType_JOIN_REQUEST,
		SenderPeerId:    currPeerID,
		RecipientPeerId: "",
		Status:          group.INVITE_STATUS_PENDING,
	}, authContext)
	if err != nil {
		return err
	}
	localDir, err := c.readInput("Enter the local directory to sync:")
	if err != nil {
		return fmt.Errorf("read local directory: %w", err)
	}
	if localDir == "" {
		c.l.Println("Local directory is required.")
		return nil
	}
	if !validateLocalDir(localDir) {
		c.l.Println("Invalid directory location.")
		return nil
	}
	if err = config.SaveLocalDir(currPeerID, config.LocalDirConfig{
		GroupID:  groupID,
		LocalDir: localDir,
	}); err != nil {
		return fmt.Errorf("save local directory config: %w", err)
	}
	c.chunkAndHashFile(localDir)
	c.l.Println("Join request sent successfully.")
	return nil
}
