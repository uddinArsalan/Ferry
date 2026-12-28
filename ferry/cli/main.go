package cli

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"sort"
	"strconv"
	"strings"

	"github.com/uddinArsalan/ferry-proto/auth"
	"github.com/uddinArsalan/ferry-proto/group"
	"github.com/uddinArsalan/ferry-proto/peer"
	"github.com/uddinArsalan/ferry/chunker"
	"github.com/uddinArsalan/ferry/config"
	"github.com/uddinArsalan/ferry/peers"
	"github.com/uddinArsalan/ferry/sqlite"
	"github.com/uddinArsalan/ferry/tcp"
	"github.com/uddinArsalan/ferry/watcher"
	zkeyring "github.com/zalando/go-keyring"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type Cli struct {
	ctx         context.Context
	l           *log.Logger
	warnLogger  *log.Logger
	errorLogger *log.Logger
	authClient  auth.AuthServiceClient
	groupClient group.GroupServiceClient
	peerClient  peer.PeerServiceClient
	sc          *bufio.Scanner
	pm          *peers.PeerManager
	server      *tcp.Node
	watcher     *watcher.Watcher
	commandArgs []string
	chunker     chunker.Chunker
	sqliteDB    *sqlite.DB
}

type Command struct {
	Name        string
	Description string
	Callback    func() error
}

func NewCli(
	ctx context.Context,
	l *log.Logger,
	authClient auth.AuthServiceClient,
	groupClient group.GroupServiceClient,
	peerClient peer.PeerServiceClient,
	pm *peers.PeerManager,
	server *tcp.Node,
	watcher *watcher.Watcher,
	chunker chunker.Chunker,
	sqliteDB *sqlite.DB,
) Cli {
	return Cli{
		ctx:         ctx,
		l:           l,
		warnLogger:  log.New(os.Stdout, "[CLI WARN] ", 0),
		errorLogger: log.New(os.Stderr, "[CLI ERROR] ", log.LstdFlags),
		authClient:  authClient,
		groupClient: groupClient,
		peerClient:  peerClient,
		pm:          pm,
		server:      server,
		sc:          bufio.NewScanner(os.Stdin),
		watcher:     watcher,
		chunker:     chunker,
		sqliteDB:    sqliteDB,
	}
}

func toSlice(words string) []string {
	return strings.Fields(words)
}

func (c *Cli) getAvailableCommands() map[string]Command {
	return map[string]Command{
		"exit": {
			Name: "exit", Description: "exit the CLI", Callback: c.exit,
		},
		"help": {
			Name: "help", Description: "show available commands", Callback: c.help,
		},
		"login": {
			Name: "login", Description: "log in", Callback: c.login,
		},
		"status": {
			Name: "status", Description: "show login, peer, and sync status", Callback: c.status,
		},
		"init": {
			Name: "init", Description: "initialize this peer", Callback: c.initPeer,
		},
		"start": {
			Name: "start", Description: "start syncing configured groups", Callback: c.Start,
		},
		"refresh": {
			Name: "refresh", Description: "refresh login tokens", Callback: c.refresh,
		},
		"invite peer": {
			Name: "invite peer <peer_id> <group_id>", Description: "invite a peer to a group",
			Callback: c.invitePeerToGroup,
		},
		"get peer": {
			Name: "get peer", Description: "get current peer details",
			Callback: c.getPeer,
		},
		"invite accept": {
			Name: "invite accept <request_id>", Description: "accept a peer invitation",
			Callback: c.acceptInvite,
		},
		"invite reject": {
			Name: "invite reject <request_id>", Description: "reject a peer invitation",
			Callback: c.rejectInvite,
		},
		"join": {
			Name: "join <group_id>", Description: "request to join a group",
			Callback: c.sendJoinReqToGroup,
		},
		"join accept": {
			Name: "join accept <request_id>", Description: "accept a group join request",
			Callback: c.acceptJoin,
		},
		"join reject": {
			Name: "join reject <request_id>", Description: "reject a group join request",
			Callback: c.rejectJoin,
		},
		"get pending invites": {
			Name: "get pending invites", Description: "show pending invitations",
			Callback: c.getAllPendingInvites,
		},
		"get join-requests sent": {
			Name: "get join-requests sent", Description: "show join requests sent by this peer",
			Callback: c.getAllJoinReqByPeer,
		},
		"get join-requests received": {
			Name: "get join-requests received", Description: "show join requests received by this peer",
			Callback: c.getAllJoinReqForPeer,
		},
		"create group": {
			Name: "create group", Description: "create a group",
			Callback: c.createGroup,
		},
		"get groups": {
			Name: "get groups", Description: "list all groups of current peer",
			Callback: c.listGroups,
		},
	}
}

func (c *Cli) TakeUserParams() {
	for {
		fmt.Print("> ")
		if !c.sc.Scan() {
			if err := c.sc.Err(); err != nil {
				c.reportError("read command", err)
			}
			return
		}
		c.commandArgs = toSlice(c.sc.Text())
		if len(c.commandArgs) == 0 {
			continue
		}

		command, ok := c.findCommand(c.commandArgs)
		if !ok {
			c.l.Println("Unknown command. Type 'help' to see available commands.")
			continue
		}
		if err := command.Callback(); err != nil {
			c.reportError(command.Name, err)
		}
		if strings.EqualFold(c.commandArgs[0], "exit") {
			return
		}
	}
}

func (c *Cli) findCommand(args []string) (Command, bool) {
	commands := c.getAvailableCommands()
	for end := len(args); end > 0; end-- {
		name := strings.ToLower(strings.Join(args[:end], " "))
		if command, ok := commands[name]; ok {
			return command, true
		}
	}
	return Command{}, false
}

func (c *Cli) exit() error {
	return nil
}

func (c *Cli) help() error {
	c.l.Println("Available commands:")
	names := make([]string, 0)
	for name := range c.getAvailableCommands() {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		cmd := c.getAvailableCommands()[name]
		c.l.Printf("  %-36s %s", cmd.Name, cmd.Description)
	}
	return nil
}

func (c *Cli) info(format string, args ...any) {
	c.l.Printf(format, args...)
}

func (c *Cli) warn(format string, args ...any) {
	c.warnLogger.Printf(format, args...)
}

func (c *Cli) reportError(action string, err error) {
	c.errorLogger.Printf("%s: %s", action, FormatError(err))
}

func FormatError(err error) string {
	if errors.Is(err, ErrNotLoggedIn) || errors.Is(err, zkeyring.ErrNotFound) {
		return "not logged in — run 'login' first"
	}
	if st, ok := status.FromError(err); ok {
		switch st.Code() {
		case codes.Unauthenticated:
			return "session expired or invalid — run 'login' or 'refresh'"
		case codes.Unavailable:
			return "cannot reach Ferry server — make sure the server is running"
		case codes.NotFound, codes.PermissionDenied, codes.AlreadyExists, codes.InvalidArgument:
			return st.Message()
		default:
			return fmt.Sprintf("%s (%s)", st.Message(), st.Code())
		}
	}
	return err.Error()
}

func (c *Cli) requirePeerID() (string, error) {
	peerID, err := c.pm.GetPeerId()
	if err != nil {
		return "", fmt.Errorf("get local peer ID: %w", err)
	}
	if peerID == "" {
		return "", errors.New("peer is not initialized — run 'init' first")
	}
	return peerID, nil
}

func (c *Cli) status() error {
	c.l.Printf("Keyring service: %s", envOrDefault("FERRY_KEYRING_SERVICE", "(default)"))
	if !HasTokens() {
		c.l.Println("Auth: not logged in (run 'login')")
		return nil
	}
	c.l.Println("Auth: logged in")

	peerID, err := c.pm.GetPeerId()
	if err != nil || peerID == "" {
		c.l.Println("Peer: not initialized (run 'init')")
		return nil
	}
	c.l.Printf("Peer ID: %s", peerID)

	authCtx, err := AuthContext()
	if err == nil {
		if _, err := c.peerClient.GetPeer(c.ctx, &peer.GetPeerRequest{PeerId: peerID}, authCtx); err != nil {
			if status.Code(err) == codes.NotFound {
				c.l.Println("Registration: not registered on server (run 'init')")
			} else {
				c.l.Printf("Registration: unknown (%s)", FormatError(err))
			}
		} else {
			c.l.Println("Registration: registered")
		}
	}

	dirs, err := config.GetLocalDirs(peerID)
	if err == nil {
		c.l.Printf("Configured sync groups: %d", len(dirs))
		for gid, dir := range dirs {
			c.l.Printf("  %s -> %s", gid, dir)
		}
	}
	return nil
}

func envOrDefault(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func (c *Cli) readInput(prompt string) (string, error) {
	c.l.Println(prompt)
	if !c.sc.Scan() {
		return "", c.sc.Err()
	}
	return c.sc.Text(), nil
}

func (c *Cli) requestIDArg(index int, usage string) (int64, bool) {
	value := c.commandArg(index)
	if value == "" {
		c.l.Printf("request ID is required (usage: %s)", usage)
		return 0, false
	}
	requestID, err := strconv.ParseInt(value, 10, 64)
	if err != nil || requestID < 0 {
		c.l.Printf("invalid request ID %q (usage: %s)", value, usage)
		return 0, false
	}
	return requestID, true
}

func (c *Cli) commandArg(index int) string {
	if index < 0 || index >= len(c.commandArgs) {
		return ""
	}
	return c.commandArgs[index]
}

func validateLocalDir(localDir string) bool {
	info, err := os.Stat(localDir)
	if err != nil {
		return false
	}

	return info.IsDir()
}
