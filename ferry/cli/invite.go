package cli

import (
	"github.com/uddinArsalan/ferry-proto/group"
	"github.com/uddinArsalan/ferry/config"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func (c *Cli) invitePeerToGroup() {
	authContext, err := AuthContext()
	if err != nil {
		c.reportError("invite peer: get authentication", err)
		return
	}
	peerID, groupID := c.commandArg(2), c.commandArg(3)
	currPeerID, err := c.pm.GetPeerId()
	if err != nil {
		c.reportError("invite peer: get local peer ID", err)
		return
	}
	if currPeerID == "" {
		c.l.Println("Peer is not initialized. Run 'init' first.")
		return
	}
	if peerID == "" {
		c.l.Println("Peer ID is required. Usage: invite peer <peer_id> <group_id>")
		return
	}
	if groupID == "" {
		c.l.Println("Group ID is required. Usage: invite peer <peer_id> <group_id>")
		return
	}
	_, err = c.groupClient.CreateJoinRequest(c.ctx, &group.CreateJoin{
		GroupId:         groupID,
		Type:            group.JoinType_INVITE,
		SenderPeerId:    currPeerID,
		RecipientPeerId: peerID,
		Status:          group.INVITE_STATUS_PENDING,
	}, authContext)
	if err != nil {
		c.reportError("invite peer: create invitation", err)
		return
	}
	c.l.Println("Peer Invited successfully")
}

func (c *Cli) getAllPendingInvites() {
	authContext, err := AuthContext()
	if err != nil {
		c.reportError("list invitations: get authentication", err)
		return
	}
	currPeerID, err := c.pm.GetPeerId()
	if err != nil {
		c.reportError("list invitations: get local peer ID", err)
		return
	}
	if currPeerID == "" {
		c.l.Println("Peer is not initialized. Run 'init' first.")
		return
	}
	pendingInvites, err := c.groupClient.GetAllPendingInvites(c.ctx, &group.GetAllPendingRequest{
		PeerId: currPeerID,
	}, authContext)
	if err != nil {
		c.reportError("list invitations", err)
		return
	}
	for _, invite := range pendingInvites.PendingInviteRequests {
		c.l.Printf("Invite Request:\n  Request ID: %v\n  Group Name: %v\n  Sender Peer Name: %v\n",
			invite.RequestId, invite.GroupName, invite.SenderPeerName)
	}
}

func (c *Cli) rejectInvite() {
	authContext, err := AuthContext()
	if err != nil {
		c.reportError("reject invitation: get authentication", err)
		return
	}
	requestID, ok := c.requestIDArg(2, "invite reject <request_id>")
	if !ok {
		return
	}
	currPeerID, err := c.pm.GetPeerId()
	if err != nil {
		c.reportError("reject invitation: get local peer ID", err)
		return
	}
	_, err = c.groupClient.RespondToJoinRequest(c.ctx, &group.RespondToJoinReqRequest{
		RequestId: requestID,
		PeerId:    currPeerID,
		Action:    group.Action_REJECT,
	}, authContext)
	if err != nil {
		c.reportError("reject invitation", err)
	}
}

func (c *Cli) acceptInvite() {
	authContext, err := AuthContext()
	if err != nil {
		c.reportError("accept invitation: get authentication", err)
		return
	}
	requestID, ok := c.requestIDArg(2, "invite accept <request_id>")
	if !ok {
		return
	}
	currPeerID, err := c.pm.GetPeerId()
	if err != nil {
		c.reportError("accept invitation: get local peer ID", err)
		return
	}
	req, err := c.groupClient.GetJoinRequest(c.ctx, &group.GetJoinReq{RequestId: requestID}, authContext)
	if err != nil {
		if status.Code(err) == codes.NotFound {
			c.l.Println("Invitation request not found.")
		} else {
			c.reportError("accept invitation: get request", err)
		}
		return
	}
	if req.RecipientPeerId != currPeerID {
		c.l.Println("invalid request id")
		return
	}
	_, err = c.groupClient.RespondToJoinRequest(c.ctx, &group.RespondToJoinReqRequest{
		RequestId: requestID,
		PeerId:    currPeerID,
		Action:    group.Action_ACCEPT,
	}, authContext)
	if err != nil {
		c.reportError("accept invitation", err)
		return
	}
	localDir, err := c.readInput("Enter the local directory to sync:")
	if err != nil {
		c.reportError("accept invitation: read local directory", err)
		return
	}
	if localDir == "" {
		c.l.Println("Local directory is required.")
		return
	}
	if !validateLocalDir(localDir) {
		c.l.Printf("invalid directory location")
		return
	}
	err = config.SaveLocalDir(currPeerID, config.LocalDirConfig{
		GroupID: req.GroupId, LocalDir: localDir,
	})
	if err != nil {
		c.reportError("accept invitation: save local directory config", err)
		return
	}
	c.pm.AddGroup(req.GroupId, req.GroupName)
	if err = c.pm.AddPeerToGroup(currPeerID, req.GroupId, localDir); err != nil {
		c.reportError("accept invitation: add local peer to group", err)
		return
	}
	c.chunkAndHashFile(localDir)
	go c.watcher.WatchFile(localDir, req.GroupId)
}
