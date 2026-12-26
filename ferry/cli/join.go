package cli

import (
	"github.com/uddinArsalan/ferry-proto/group"
	"github.com/uddinArsalan/ferry/config"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func (c *Cli) getAllJoinReqByPeer() {
	authContext, err := AuthContext()
	if err != nil {
		c.reportError("list sent join requests: get authentication", err)
		return
	}
	currPeerID, err := c.pm.GetPeerId()
	if err != nil {
		c.reportError("list sent join requests: get local peer ID", err)
		return
	}
	if currPeerID == "" {
		c.l.Println("Peer is not initialized. Run 'init' first.")
		return
	}
	pendingJoinReq, err := c.groupClient.GetAllPendingJoinRequestsBySender(c.ctx, &group.GetAllPendingRequest{
		PeerId: currPeerID,
	}, authContext)
	if err != nil {
		c.reportError("list sent join requests", err)
		return
	}
	for _, join := range pendingJoinReq.PendingJoinRequests {
		c.l.Printf("Invite Req: %v\nGroup ID: %v\nGroup Name: %v\nSender Peer Name: %v\nRecipient Peer Name: %v\n\n",
			join.RequestId, join.GroupId, join.GroupName, join.SenderPeerName, join.RecipientPeerName)
	}
}

func (c *Cli) getAllJoinReqForPeer() {
	authContext, err := AuthContext()
	if err != nil {
		c.reportError("list received join requests: get authentication", err)
		return
	}
	currPeerID, err := c.pm.GetPeerId()
	if err != nil {
		c.reportError("list received join requests: get local peer ID", err)
		return
	}
	if currPeerID == "" {
		c.l.Println("Peer is not initialized. Run 'init' first.")
		return
	}
	pendingJoinReq, err := c.groupClient.GetAllPendingJoinRequestsForOwner(c.ctx, &group.GetAllPendingRequest{
		PeerId: currPeerID,
	}, authContext)
	if err != nil {
		c.reportError("list received join requests", err)
		return
	}
	for _, join := range pendingJoinReq.PendingJoinRequests {
		c.l.Printf("Invite Req: %v\nGroup ID: %v\nGroup Name: %v\nSender Peer Name: %v\nRecipient Peer Name: %v\n\n",
			join.RequestId, join.GroupId, join.GroupName, join.SenderPeerName, join.RecipientPeerName)
	}
}

func (c *Cli) acceptJoin() {
	authContext, err := AuthContext()
	if err != nil {
		c.reportError("accept join request: get authentication", err)
		return
	}
	requestID, ok := c.requestIDArg(2, "join accept <request_id>")
	if !ok {
		return
	}
	currPeerID, err := c.pm.GetPeerId()
	if err != nil {
		c.reportError("accept join request: get local peer ID", err)
		return
	}
	_, err = c.groupClient.GetJoinRequest(c.ctx, &group.GetJoinReq{RequestId: requestID}, authContext)
	if err != nil {
		if status.Code(err) == codes.NotFound {
			c.l.Println("Join request not found.")
		} else {
			c.reportError("accept join request: get request", err)
		}
		return
	}
	_, err = c.groupClient.RespondToJoinRequest(c.ctx, &group.RespondToJoinReqRequest{
		RequestId: requestID,
		PeerId:    currPeerID,
		Action:    group.Action_ACCEPT,
	}, authContext)
	if err != nil {
		c.reportError("accept join request", err)
	}
}

func (c *Cli) rejectJoin() {
	authContext, err := AuthContext()
	if err != nil {
		c.reportError("reject join request: get authentication", err)
		return
	}
	requestID, ok := c.requestIDArg(2, "join reject <request_id>")
	if !ok {
		return
	}
	currPeerID, err := c.pm.GetPeerId()
	if err != nil {
		c.reportError("reject join request: get local peer ID", err)
		return
	}
	_, err = c.groupClient.RespondToJoinRequest(c.ctx, &group.RespondToJoinReqRequest{
		RequestId: requestID,
		PeerId:    currPeerID,
		Action:    group.Action_REJECT,
	}, authContext)
	if err != nil {
		c.reportError("reject join request", err)
	}
}

func (c *Cli) sendJoinReqToGroup() {
	authContext, err := AuthContext()
	if err != nil {
		c.reportError("send join request: get authentication", err)
		return
	}
	groupID := c.commandArg(1)
	if groupID == "" {
		c.l.Println("Group ID is required. Usage: join <group_id>")
		return
	}
	currPeerID, err := c.pm.GetPeerId()
	if err != nil {
		c.reportError("send join request: get local peer ID", err)
		return
	}
	if currPeerID == "" {
		c.l.Println("Peer is not initialized. Run 'init' first.")
		return
	}
	_, err = c.groupClient.CreateJoinRequest(c.ctx, &group.CreateJoin{
		GroupId:         groupID,
		Type:            group.JoinType_JOIN_REQUEST,
		SenderPeerId:    currPeerID,
		RecipientPeerId: "",
		Status:          group.INVITE_STATUS_PENDING,
	}, authContext)
	if err != nil {
		c.reportError("send join request: create request", err)
		return
	}
	localDir, err := c.readInput("Enter the local directory to sync:")
	if err != nil {
		c.reportError("join request: read local directory", err)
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
		GroupID:  groupID,
		LocalDir: localDir,
	})
	if err != nil {
		c.reportError("join request: save local directory config", err)
		return
	}
	c.chunkAndHashFile(localDir)
	c.l.Println("join request sent successfully")
}
