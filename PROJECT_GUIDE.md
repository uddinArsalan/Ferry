# Ferry project guide

This guide explains how Ferry works, what is unfinished, and how to test changes. It uses short examples and plain language. Code marked **example** shows a useful pattern; it is not necessarily code that already exists in Ferry. Go snippets may need imports and a package declaration when copied into a file.

## 1. What is in this repository?

Ferry has two Go modules. The gRPC definitions are in the separate `github.com/uddinArsalan/ferry-proto` module.

| Folder | What it does | Good starting files |
| --- | --- | --- |
| `registry/` | Accounts, peers, groups, membership, invitations, and database storage | `registry/cmd/main.go`, `registry/internals/server/`, `registry/internals/repository/`, `registry/migrations/` |
| `ferry/` | CLI, local peer key, local folders, group snapshot, file watcher, and peer connections | `ferry/cmd/main.go`, `ferry/cli/main.go`, `ferry/config/`, `ferry/watcher/`, `ferry/tcp/libp2p.go` |

A simple way to picture it:

1. **Registry:** decides which peers belong to each group.
2. **This computer:** remembers its peer key and which local folder belongs to each group.
3. **Peer connection:** should send file changes between group members.

These jobs are separate. The registry should not store a person's local folder path. A local config file cannot grant group access. A network connection alone does not prove that a peer may receive a group's files.

## 2. What works today?

The code can log in, register a peer, call group and request RPCs, save local folder settings, fetch a group snapshot, start a watcher, and open libp2p streams.

**Files are not actually synchronized yet.** The active transport in `ferry/tcp/libp2p.go` sends a small JSON message with an operation and path. The receiving side reads and logs bytes. It does not fetch file contents, safely write a file, confirm success, or recover missed changes. A successful connection or write is not proof that a file arrived.

Build and test the steps in order: membership, peer connection, message framing, then file contents on disk.

## 3. Important words in simple terms

- **User:** the account that logs in.
- **Peer:** one Ferry installation's cryptographic identity. The peer ID comes from its private key. Two devices should usually have different keys.
- **Group:** the shared collection of files.
- **Local root:** the folder this peer uses for a group. Each peer chooses its own folder.
- **Relative path:** a path inside that folder, such as `docs/plan.md`. This is what should be sent to another peer.

For example, the same group can be stored in different places:

```text
Peer A: group G -> /Users/ana/Work/notes
Peer B: group G -> /tmp/ferry-b/notes
Shared file name: docs/plan.md
```

Never send Peer A's absolute path and use it as Peer B's destination. Send `docs/plan.md`; Peer B combines that name with its own root. Reject paths such as `../outside.txt` so a message cannot write outside the group folder.

The private key currently comes from the OS keyring (`ferry/keyring/` and `ferry/utils/`). Reopening the same key gives the same peer ID. For tests, create two temporary keys; do not clear or depend on a developer's real keyring.

## 4. Trace a feature from start to finish

When debugging, follow the user's action through each layer. Ask: what input did it receive, what state changed, and what could I inspect to prove it worked?

### Start and log in

`ferry/cmd/main.go` wires up the client, peer manager, key, watcher, network node, snapshot worker, and CLI. `initPeer` in `ferry/cli/main.go` authenticates and registers or checks the local peer.

The peer key must stay stable. If keyring access fails, silently making a new key would make this computer look like a new peer and lose its old memberships.

There are startup issues to keep in mind:

- The snapshot worker can call the registry before login has provided tokens.
- `initPeer` gets a network address from `Node.GetAddrsAndPort`; the host binds to `0.0.0.0`, which is a listening address and may not be reachable by another computer.
- Startup should eventually be ordered: load local settings and key, log in, verify/register peer, fetch groups, check local folders, then start watchers and connections.

### Create a group

The CLI currently creates a group, creates owner membership separately, asks for a folder, saves that folder, updates memory, and starts watching it.

If the registry creates the group but a later step fails, the user can be left with a half-finished group. Check the folder before creating remote state where possible. The registry should create the group and its owner membership together in one database transaction. If saving local settings fails afterward, report that local setup needs repair.

The server should decide who the owner is from the logged-in user and validated peer. It should not trust a request that simply says “make me OWNER.”

### Invite someone or ask to join

An invitation and a join request go in opposite directions:

```text
Invitation:   member A invites peer B to group G
Join request: peer B asks to join group G; a reviewer receives the request
```

The registry must check permission when it saves the request. A check done earlier by the CLI can become stale, and another client can skip the CLI entirely. The server should verify the sender, group, recipient, membership, request type, and duplicate pending requests against current database state.

### Accept or reject

Currently, the CLI can update a request's status and create membership in separate calls. If the first succeeds and the second fails, the request says accepted but the peer is not a member.

The registry should make the decision in one transaction: verify the request is pending, verify the actor and request type, update the status, and (for acceptance) add membership. Either all of these changes save, or none do. The joining peer chooses its own local folder after acceptance.

### Refresh groups and start watching

`ferry/worker/map_sync/main.go` refreshes group data. `PeerManager` in `ferry/peers/peer.go` stores peers and groups in shared maps.

Build and validate the full new snapshot before replacing the old one. Replace related maps together so another goroutine cannot see a half-updated snapshot. Return copies from read methods so callers cannot change shared state accidentally. Start a watcher only if the peer is a member and has a valid local folder.

The current watcher can start a new goroutine reading shared fsnotify channels each time `WatchFile` is called. With multiple groups, one goroutine can consume another group's event and label it incorrectly. It also emits absolute paths and has no clean per-group stop. Fix event ownership and cancellation before relying on watcher-based transfer tests.

### Send and receive a file

A complete file update should follow this path:

```text
file changes
  -> identify group and relative path
  -> read the file bytes
  -> send a framed message
  -> receiver checks membership and path
  -> receiver writes and checks the bytes
  -> receiver acknowledges success
```

The stream is a byte stream: one write does not guarantee one read. Add message framing (for example, a length prefix), a size limit, and a versioned message format. The receiver should write to a temporary file, check the byte count and hash, then rename it into place. This avoids leaving a partially written destination if transfer fails.

### Example: reject unsafe paths

This small example shows the kind of check a receiver needs before writing a relative path. Keep the group root local; do not accept it from the sender.

```go
func destination(root, rel string) (string, error) {
	if filepath.IsAbs(rel) {
		return "", errors.New("path must be relative")
	}

	clean := filepath.Clean(rel)
	if clean == "." || clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
		return "", errors.New("path escapes group folder")
	}

	return filepath.Join(root, clean), nil
}
```

This is only the lexical path check. A production receiver must also prevent symlink escapes when it opens/writes the destination.

## 5. Small tests that teach one thing

The repository has only a few exploratory tests. Some existing tests read the real OS keyring or log token values; avoid using real credentials in tests. `ferry/tcp/tcp_test.go` has a commented connection experiment, `ferry/watcher/watcher_test.go` is commented out, and most registry packages have no tests.

### Example: test path validation

Put a test beside the path helper (for example, in `ferry/.../path_test.go`). This table-driven test checks normal names and common escape attempts:

```go
func TestDestination(t *testing.T) {
	root := t.TempDir()
	tests := []struct {
		name    string
		wantErr bool
	}{
		{"docs/plan.md", false},
		{"../outside.txt", true},
		{filepath.Join(root, "outside.txt"), true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := destination(root, tt.name)
			if (err != nil) != tt.wantErr {
				t.Fatalf("destination(%q) error = %v, wantErr %v", tt.name, err, tt.wantErr)
			}
		})
	}
}
```

`t.TempDir()` gives the test its own temporary folder and cleans it up afterward. Tests should not read a real home directory, keyring, or live database unless the test explicitly sets up an isolated one.

### Example: test a file write with temporary folders

Before adding networking, test the receiver's local write function directly. Here is the shape of the assertion once such a function exists:

```go
func TestApplyWritesFileUnderRoot(t *testing.T) {
	root := t.TempDir()
	want := []byte("hello ferry")

	err := applyFile(root, "docs/hello.txt", want) // example API
	if err != nil {
		t.Fatal(err)
	}

	got, err := os.ReadFile(filepath.Join(root, "docs", "hello.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("file contents = %q, want %q", got, want)
	}
}
```

The `applyFile` function shown here does not exist yet; this example describes a small receiver function worth implementing and testing.

### Example: test two different identities

The peer manager currently reads the peer ID internally with `utils.GetPeerId()`, which makes it hard to test two peers safely. Add a constructor that accepts a key or peer ID, then test with two generated keys. The important checks are:

```go
if peerA.ID() == peerB.ID() {
	t.Fatal("test peers must have different identities")
}
```

Do not add a production test hook that changes the real keyring. Inject the test keys into the objects under test.

## 6. A useful order for implementation

Each step sets up the next one. Keep each test focused on one behavior.

1. **Make registry permissions correct.** Read migrations, domain types, `group_repository.go`, and `group_service.go`. Test who can create, invite, join, accept, and reject. Make acceptance and membership one transaction.
2. **Make local state replaceable in tests.** Pass peer keys/IDs and config directories into constructors. Use temporary directories in tests instead of the real keyring and home folder.
3. **Fix snapshots and watcher lifecycle.** Replace a complete snapshot at once. Give each event the right group and relative path. Make start/stop repeatable.
4. **Connect two test peers.** Use generated keys, loopback addresses, and ephemeral ports. Check that refreshing twice does not add duplicate connections.
5. **Transfer one file.** Start with create/update only. Verify the received bytes match. Add framing, size limits, safe paths, and acknowledgment.
6. **Handle missed events and conflicts.** Add a scan after restart. Decide what delete, rename, symlink, and simultaneous edits should mean before implementing them.
7. **Document setup for a new developer.** Once the core path works, write down database/certificate setup and how to run repeatable tests.

## 7. Example test plan for two peers

Use one local test process with two hosts and two temporary folders. Do not use two physical machines to debug basic message handling.

1. Generate two private keys and confirm their peer IDs differ.
2. Start two hosts on loopback with ephemeral ports and connect them using their actual addresses.
3. Give each peer a separate manager and local folder, but the same test group ID.
4. Send two messages in a row and then one message split into small writes. The receiver must decode complete messages.
5. Create/update a file on A and check its bytes on B. Repeat from B to A.
6. Try `../outside.txt`, an absolute path, a wrong group, a bad hash, and a truncated message. Confirm each is rejected and an outside sentinel file is unchanged.
7. Stop and restart a peer with the same key. Check that workers exit cleanly and the peer ID stays the same.

Keep a separate registry test using a disposable PostgreSQL database. SQL authorization, transactions, enum conversion, and JSONB decoding need real database coverage; a mocked repository cannot prove those details.

Useful commands after tests are isolated from real credentials:

```sh
cd ferry && go test ./...
cd registry && go test ./...
cd ferry && go test -race ./peers ./watcher ./tcp
```

The race detector finds some concurrent memory mistakes. It does not prove that permissions, paths, or file contents are correct.

## 8. Where to look for common questions

| Question | Read in this order |
| --- | --- |
| How does login reach later RPCs? | `ferry/cli/main.go` → `ferry/cli/auth_tokens.go` → `ferry/keyring/keyring.go` → `registry/interceptor/auth_interceptor.go` → `registry/internals/server/auth/auth_service.go` |
| Who owns a peer ID? | `ferry/utils/utils.go` → `ferry/keyring/keyring.go` → `ferry/cli/main.go` (`initPeer`) → `registry/internals/server/peer/peer_service.go` → `registry/internals/repository/peer_repository.go` |
| How does a peer see its groups? | `ferry/cli/main.go` (`createGroup`) → `registry/internals/server/group/group_service.go` → `registry/internals/repository/group_repository.go` → `registry/migrations/` → `ferry/worker/map_sync/main.go` |
| How does a file change reach the network? | `ferry/watcher/watcher.go` → `ferry/types/event.go` → `ferry/cmd/main.go` → `ferry/tcp/libp2p.go` → `ferry/peers/peer.go` |
| What happens to received data today? | `ferry/tcp/libp2p.go` (`handleStream` / `readData`): bytes are logged; they are not applied to a local file yet. |
| Where should receiving a file live? | Add a receiver/apply component that checks the group and relative path and writes under the local root. Test it directly before connecting it to fsnotify. |

## 9. Known risks worth checking while working

- `GetPeerSyncSnapshot` in `registry/internals/repository/group_repository.go` now reads peer rows directly. Keep the scan order in sync with the SQL columns and check row errors.
- Some repository queries read role/type/status text into integer enum fields. Convert with explicit switches and reject unknown values.
- The auth interceptor proves who logged in; each service still needs to check that the user may access the requested peer or group.
- `PeerManager` has nested locking and returns pointers/maps that callers can mutate. Keep shared state behind the lock and return copies.
- `ConnectToPeers` now skips peers that already have a registered stream and attempts a new connection when no stream exists. Keep tests for both cases as this code changes.
- `SaveLocalDir` creates the selected path. A typo can create a new empty folder. Validate the chosen folder and report malformed config instead of silently skipping it.
- Local config is under `~/.ferry/config/group`; it should remain local and should not be sent to the registry.

Use these as starting points for code review, not as a substitute for tracing the current function and writing a focused test.
