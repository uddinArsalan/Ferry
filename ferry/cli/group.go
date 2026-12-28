package cli

import (
	"fmt"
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
func (c *Cli) createGroup() error {
	authContext, err := AuthContext()
	if err != nil {
		return err
	}
	currPeerID, err := c.requirePeerID()
	if err != nil {
		return err
	}
	name, err := c.readInput("Enter the group name:")
	if err != nil {
		return fmt.Errorf("read group name: %w", err)
	}
	if name == "" {
		c.l.Println("Group name is required.")
		return nil
	}
	c.info("Creating group...")

	groupID, err := utils.NewId()
	if err != nil {
		return fmt.Errorf("create group ID: %w", err)
	}

	_, err = c.groupClient.CreateGroup(c.ctx,
		&group.CreateGroupRequest{GroupId: groupID, Name: name, PeerId: currPeerID}, authContext)
	if err != nil {
		return err
	}

	c.pm.AddGroup(groupID, name)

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

	// need to persist (groupid,local_dir) so if client disconnects and connect again
	if err = config.SaveLocalDir(currPeerID, config.LocalDirConfig{
		GroupID:  groupID,
		LocalDir: localDir,
	}); err != nil {
		return fmt.Errorf("save local directory config: %w", err)
	}

	if err = c.pm.AddPeerToGroup(currPeerID, groupID, localDir); err != nil {
		return fmt.Errorf("add local peer to group: %w", err)
	}
	c.chunkAndHashFile(localDir)
	go c.watcher.WatchFile(localDir, groupID)

	c.l.Printf("Group created successfully Group ID = %v\n", groupID)
	return nil
}

func (c *Cli) listGroups() error {
	authContext, err := AuthContext()
	if err != nil {
		return err
	}
	currPeerID, err := c.requirePeerID()
	if err != nil {
		return err
	}
	groups, err := c.groupClient.GetGroupsForPeer(c.ctx, &peer.GetPeerRequest{
		PeerId: currPeerID,
	}, authContext)
	if err != nil {
		if status.Code(err) == codes.NotFound {
			c.l.Println("No groups found for this peer.")
			return nil
		}
		return err
	}
	for _, g := range groups.Groups {
		c.l.Printf(
			"Group ID: %s\nGroup Name: %s\nCreated At: %s\n\n",
			g.GroupId,
			g.Name,
			g.CreatedAt.AsTime().Format("02-Jan-2006 03:04 PM"),
		)
	}
	return nil
}
