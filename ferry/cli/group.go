package cli

import (
	"github.com/uddinArsalan/ferry-proto/group"
	"github.com/uddinArsalan/ferry-proto/peer"
	"github.com/uddinArsalan/ferry/config"
	"github.com/uddinArsalan/ferry/utils"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// when this peer create a group it should also provide its local dir
// whether it will be a part of group or not ?
// if not then it will just invite other peers that will provide local dir and
// this will just be a admin/owner for req and all
// otherwise it will be the owner as well as the member
// sync id represent local grp id
func (c *Cli) createGroup() {
	authContext, err := AuthContext()
	if err != nil {
		c.reportError("create group: get authentication", err)
		return
	}
	name, err := c.readInput("Enter the group name:")
	if err != nil {
		c.reportError("create group: read group name", err)
		return
	}
	if name == "" {
		c.l.Println("Group name is required.")
		return
	}
	c.l.Println("Wait till we create your group...")

	groupID, err := utils.NewId()
	if err != nil {
		c.reportError("create group ID", err)
		return
	}

	currPeerID, err := c.pm.GetPeerId()
	if err != nil {
		c.reportError("get local peer ID", err)
		return
	}

	_, err = c.groupClient.CreateGroup(c.ctx,
		&group.CreateGroupRequest{GroupId: groupID, Name: name, PeerId: currPeerID}, authContext)
	if err != nil {
		c.reportError("create group on server", err)
		return
	}

	c.pm.AddGroup(groupID, name)

	localDir, err := c.readInput("Enter the local directory to sync:")
	if err != nil {
		c.reportError("read local directory", err)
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

	// need to persist (groupid,local_dir) so if client disconnects and connect again
	err = config.SaveLocalDir(currPeerID, config.LocalDirConfig{
		GroupID:  groupID,
		LocalDir: localDir,
	})
	if err != nil {
		c.reportError("save local directory config", err)
		return
	}

	if err = c.pm.AddPeerToGroup(currPeerID, groupID, localDir); err != nil {
		c.reportError("add local peer to group", err)
		return
	}
	c.chunkAndHashFile(localDir)
	go c.watcher.WatchFile(localDir, groupID)

	c.l.Printf("Group created successfully Group ID = %v\n", groupID)
}

func (c *Cli) listGroups() {
	authContext, err := AuthContext()
	if err != nil {
		c.reportError("list groups: get authentication", err)
		return
	}
	currPeerID, err := c.pm.GetPeerId()
	if err != nil {
		c.reportError("list groups: get local peer ID", err)
		return
	}
	if currPeerID == "" {
		c.l.Println("Peer is not initialized. Run 'init' first.")
		return
	}
	groups, err := c.groupClient.GetGroupsForPeer(c.ctx, &peer.GetPeerRequest{
		PeerId: currPeerID,
	}, authContext)
	if err != nil {
		if status.Code(err) == codes.NotFound {
			c.l.Println("groups not found for this current peer")
			return
		}
		c.reportError("list groups: look up groups for curr peer", err)
		return
	}
	for _, group := range groups.Groups {
		c.l.Printf(
			"Group ID : %s\nGroup Name : %s,\nCreated At : %s\n\n",
			group.GroupId,
			group.Name,
			group.CreatedAt.AsTime().Format("02-Jan-2006 03:04 PM"),
		)
	}
}
