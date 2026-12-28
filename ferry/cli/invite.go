package cli

import (
	"fmt"

	"github.com/uddinArsalan/ferry-proto/group"
	"github.com/uddinArsalan/ferry/config"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func (c *Cli) invitePeerToGroup() error {
	authContext, err := AuthContext()
	if err != nil {
		return err
	}
	currPeerID, err := c.requirePeerID()
	if err != nil {
		return err
	}
	peerID, groupID := c.commandArg(2), c.commandArg(3)
	if peerID == "" {
		c.l.Println("Peer ID is required. Usage: invite peer <peer_id> <group_id>")
		return nil
	}
	if groupID == "" {
		c.l.Println("Group ID is required. Usage: invite peer <peer_id> <group_id>")
		return nil
	}
	_, err = c.groupClient.CreateJoinRequest(c.ctx, &group.CreateJoin{
		GroupId:         groupID,
		Type:            group.JoinType_INVITE,
		SenderPeerId:    currPeerID,
		RecipientPeerId: peerID,
		Status:          group.INVITE_STATUS_PENDING,
	}, authContext)
	if err != nil {
		return err
	}
	c.l.Println("Peer Invited successfully")
	return nil
}

func (c *Cli) getAllPendingInvites() error {
	authContext, err := AuthContext()
	if err != nil {
		return err
	}
	currPeerID, err := c.requirePeerID()
	if err != nil {
		return err
	}
	pendingInvites, err := c.groupClient.GetAllPendingInvites(c.ctx, &group.GetAllPendingRequest{
		PeerId: currPeerID,
	}, authContext)
	if err != nil {
		return err
	}
	for _, invite := range pendingInvites.PendingInviteRequests {
		c.l.Printf("Invite Request:\n  Request ID: %v\n  Group Name: %v\n  Sender Peer Name: %v\n",
			invite.RequestId, invite.GroupName, invite.SenderPeerName)
	}
	return nil
}

func (c *Cli) rejectInvite() error {
	authContext, err := AuthContext()
	if err != nil {
		return err
	}
	requestID, ok := c.requestIDArg(2, "invite reject <request_id>")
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

func (c *Cli) acceptInvite() error {
	authContext, err := AuthContext()
	if err != nil {
		return err
	}
	requestID, ok := c.requestIDArg(2, "invite accept <request_id>")
	if !ok {
		return nil
	}
	currPeerID, err := c.requirePeerID()
	if err != nil {
		return err
	}
	req, err := c.groupClient.GetJoinRequest(c.ctx, &group.GetJoinReq{RequestId: requestID}, authContext)
	if err != nil {
		if status.Code(err) == codes.NotFound {
			c.l.Println("Invitation request not found.")
			return nil
		}
		return err
	}
	if req.RecipientPeerId != currPeerID {
		c.l.Println("Invalid request ID.")
		return nil
	}
	_, err = c.groupClient.RespondToJoinRequest(c.ctx, &group.RespondToJoinReqRequest{
		RequestId: requestID,
		PeerId:    currPeerID,
		Action:    group.Action_ACCEPT,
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
		GroupID: req.GroupId, LocalDir: localDir,
	}); err != nil {
		return fmt.Errorf("save local directory config: %w", err)
	}
	c.pm.AddGroup(req.GroupId, req.GroupName)
	if err = c.pm.AddPeerToGroup(currPeerID, req.GroupId, localDir); err != nil {
		return fmt.Errorf("add local peer to group: %w", err)
	}
	c.chunkAndHashFile(localDir)
	go c.watcher.WatchFile(localDir, req.GroupId)
	return nil
}
