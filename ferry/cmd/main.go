package main

import (
	// "flag"
	"context"
	"fmt"
	"log"
	"os"
	"os/signal"
	"syscall"

	"github.com/uddinArsalan/ferry/chunker"
	"github.com/uddinArsalan/ferry/cli"
	"github.com/uddinArsalan/ferry/client"
	clientinterceptors "github.com/uddinArsalan/ferry/client_interceptors"
	"github.com/uddinArsalan/ferry/logger/ferry_logger"
	"github.com/uddinArsalan/ferry/logger/file_logger"
	"github.com/uddinArsalan/ferry/peers"
	"github.com/uddinArsalan/ferry/sqlite"
	"github.com/uddinArsalan/ferry/tcp"
	"github.com/uddinArsalan/ferry/types"
	"github.com/uddinArsalan/ferry/utils"
	"github.com/uddinArsalan/ferry/watcher"
	mapsync "github.com/uddinArsalan/ferry/worker/map_sync"
)

func main() {
	serverAddr := fmt.Sprintf("127.0.0.1:%d", 5051)

	ctx, stop := signal.NotifyContext(
		context.Background(),
		os.Interrupt,
		syscall.SIGTERM,
	)
	defer stop()

	ferryLogger := ferry_logger.NewFerryLogger()

	fileLogger, err := file_logger.NewFileLogger()
	if err != nil {
		log.Fatal(err)
	}

	defer fileLogger.Close()

	authClient, err := client.NewAuthClient(serverAddr)
	if err != nil {
		log.Fatal(err)
	}

	refreshInterceptor := clientinterceptors.NewRefreshInterceptor(ctx, fileLogger.GetLogger(), authClient)

	g, err := client.NewGRPCClient(serverAddr, refreshInterceptor.RefreshInterceptor)
	if err != nil {
		log.Fatalf("error initialising grpc client conn %v", err)
	}

	groupClient := g.NewGroupClient()
	peerClient := g.NewPeerClient()
	pm, err := peers.NewPeerManager()
	if err != nil {
		log.Fatalf("error intialisting peer manager")
	}
	eventChan := make(chan types.Event, 256)
	watcher, err := watcher.NewWatcher(eventChan)
	if err != nil {
		log.Fatal(err)
	}

	// syncer of local maps and configuration
	mapSyncer := mapsync.NewMapSyncer(ctx, fileLogger.GetLogger(), pm, groupClient, 20, *watcher)
	mapSyncer.Run()

	// node initialisation
	// initialise priv key
	privKey, err := utils.GetPrivKey()
	if err != nil {
		log.Fatal(err)
	}

	sqliteDB, err := sqlite.NewDB()
	if err != nil {
		log.Fatal(err)
	}

	chunker := chunker.NewChunker(16)

	// creating new node
	node, err := tcp.NewNode(ctx, privKey, pm, eventChan, 30, fileLogger.GetLogger(), sqliteDB, chunker)

	if err != nil {
		log.Fatal(err)
	}

	node.Start()

	appCli := cli.NewCli(ctx,
		ferryLogger.GetLogger(),
		authClient,
		groupClient,
		peerClient,
		pm, node,
		watcher, chunker, sqliteDB)
	if err := appCli.Start(); err != nil {
		ferryLogger.GetLogger().Printf("Startup note: %s", cli.FormatError(err))
	}
	appCli.TakeUserParams()

	// here we delebirately stop so when user do exit from cli other things also close
	stop()

	<-ctx.Done()

	err = node.Close()
	if err != nil {
		log.Fatal(err)
	}
	err = g.Close()
	if err != nil {
		log.Fatal(err)
	}

	err = watcher.Close()
	if err != nil {
		log.Fatal(err)
	}

	close(eventChan)
}

// Watch a folder and print file change events
// Hash a file and store the hash
// Compare two directory snapshots and list the differences
// Send one file from device A to device B
// Send it in chunks, with retry on failure
// Two-way sync, then conflict handling

// first we are checking for events possible events is
