package cli

import (
	"fmt"
	"strconv"

	"github.com/uddinArsalan/ferry-proto/peer"
	"github.com/uddinArsalan/ferry/utils"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func (c *Cli) initPeer() error {
	authContext, err := AuthContext()
	if err != nil {
		return fmt.Errorf("get authentication: %w", err)
	}
	c.l.Println("Init peer creation")
	peerID, err := utils.GetPeerId()
	if err != nil {
		return fmt.Errorf("get local peer ID: %w", err)
	}
	ln := c.server.GetAddrsAndPort()
	if len(ln) < 2 {
		return fmt.Errorf("get peer address and port: unexpected address %q", ln)
	}
	address := ln[0]
	port, err := strconv.ParseUint(ln[1], 10, 32)
	if err != nil {
		return fmt.Errorf("parse peer port %q: %w", ln[1], err)
	}
	existingPeer, err := c.peerClient.GetPeer(c.ctx, &peer.GetPeerRequest{
		PeerId: peerID,
	}, authContext)

	if err != nil {
		if status.Code(err) != codes.NotFound {
			return fmt.Errorf("look up peer: %w", err)
		}
		name, inputErr := c.readInput("Enter the peer name:")
		if inputErr != nil {
			return fmt.Errorf("read peer name: %w", inputErr)
		}
		if name == "" {
			c.l.Println("Peer name is required.")
			return nil
		}

		_, err = c.peerClient.RegisterPeer(c.ctx, &peer.RegisterPeerRequest{
			Name: name, Address: address, Port: uint32(port), PeerId: peerID,
		}, authContext)
		if err != nil {
			return fmt.Errorf("register peer: %w", err)
		}
		c.pm.AddPeer(peerID, name, address, uint32(port))
		c.l.Printf("peer created successfully Peer ID = %v", peerID)
	} else {
		if existingPeer == nil {
			return fmt.Errorf("look up peer: server returned an empty peer")
		}
		_, err = c.peerClient.CheckPeerOwnership(c.ctx, &peer.CheckPeerOwnershipRequest{
			PeerId: peerID,
		}, authContext)
		if err != nil {
			if status.Code(err) == codes.NotFound {
				return fmt.Errorf("peer not found, invalid peer id")
			}
			if status.Code(err) == codes.PermissionDenied {
				return fmt.Errorf("this device is already registered to another account")
			}
			return fmt.Errorf("check peer ownership: %w", err)
		}
		_, err = c.peerClient.UpdatePeerAddressAndPort(c.ctx, &peer.UpdatePeerRequest{
			PeerId: peerID, Address: address, Port: uint32(port),
		}, authContext)
		if err != nil {
			return fmt.Errorf("update peer address and port: %w", err)
		}
		c.pm.AddPeer(peerID, existingPeer.Name, existingPeer.Address, existingPeer.Port)
		c.l.Printf("Ferry is already initialized. Peer ID = %v", peerID)
	}
	return nil
}

func (c *Cli) getPeer() {
	authContext, err := AuthContext()
	if err != nil {
		c.reportError("get peer: get authentication", err)
		return
	}
	peerID, err := utils.GetPeerId()
	if err != nil {
		c.reportError("get local peer ID", err)
		return
	}
	p, err := c.peerClient.GetPeer(c.ctx, &peer.GetPeerRequest{
		PeerId: peerID,
	}, authContext)
	if err != nil {
		c.reportError("lookup peer: get peer", err)
		c.l.Println("peer not found: please initialise first")
		return
	}
	c.l.Printf("Peer ID: %s\n Name: %s\n Address: %s\n Port: %d",
		p.PeerId, p.Name, p.Address, p.Port)
}
