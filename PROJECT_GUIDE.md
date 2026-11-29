# Ferry: understanding the system, finding the real bugs, and building a testable v1

This is a working guide for understanding and finishing Ferry. It is written to help you reason about the software while implementing it: what each layer is responsible for, what the current code actually does, how a flow can fail even when each individual function seems reasonable, how to test the flow without moving between machines, and what to build next.

The distinction to keep in mind throughout is:

- **Intended behavior** describes the product Ferry is trying to become.
- **Current behavior** describes what the code in this repository does now.
- **Required invariant** is the condition that must remain true for the feature to be trustworthy.
- **Test evidence** is an observation that would show the invariant holds. A function returning `nil` is not enough when the real result spans the registry, disk and another peer.

The guide is deliberately focused on those ideas. It is not a catalog of every style, packaging, or production-hardening improvement that could eventually be made.

## 1. Start with the shape of the system

Ferry has two independent Go modules. The generated gRPC API comes from the external `github.com/uddinArsalan/ferry-proto` module; its protocol definitions are not in this repository.

| Module | What it owns | Where to start reading |
| --- | --- | --- |
| `registry/` | Authenticated user accounts, registered peer records, groups, group membership, join/invite requests and database persistence | `registry/cmd/main.go`, `registry/internals/server/`, `registry/internals/repository/`, `registry/migrations/` |
| `ferry/` | CLI, persistent local peer key, per-group local-folder configuration, registry snapshot cache, filesystem watcher and libp2p host | `ferry/cmd/main.go`, `ferry/cli/main.go`, `ferry/worker/map_sync/main.go`, `ferry/peers/`, `ferry/watcher/`, `ferry/tcp/libp2p.go` |

Think of the program as three systems that must agree:

1. **The registry control plane** decides which peer belongs to which group, and who is allowed to invite or approve another peer.
2. **Each Ferry installation's local state** identifies that installation and maps each group to a folder chosen on that installation.
3. **The peer data plane** connects peer identities and eventually transfers file changes between their chosen folders.

These systems have separate jobs. PostgreSQL should not hold a user's local path. A local YAML file should not grant group membership. A libp2p connection should not prove that the remote peer is allowed to receive a group's files. A filesystem event should not be treated as a completed transfer.

### What Ferry currently does, and what it does not do

Ferry can authenticate to a gRPC service, register a peer, call group/request RPCs, save local folder configuration, fetch a group snapshot, create a watcher and open libp2p hosts/streams. Those pieces are present, but they do not yet form a correct end-to-end sync path.

The active transport in `ferry/tcp/libp2p.go` serializes a small JSON value containing an event operation and the event's path. It writes that value to a stream. The receiver reads arbitrary bytes and logs them. It does not request file bytes, decode a complete message, validate a group-relative path, write a file, acknowledge completion, or recover from a missed event. Therefore, even when the watcher, connection and write calls appear successful, **no file synchronization has happened**.

This matters for planning: first prove group membership and peer lifecycle, then implement the smallest real transfer. Do not measure progress by the number of CLI commands or by successfully opening a host.

## 2. The identities and paths that are easy to confuse

### A user is not a peer

A **user** is an account authenticated by the registry. A **peer** is a libp2p key pair; the peer ID is derived from the public key. One user can own multiple peers, and each device or installation should normally have its own key. The peer ID is not a hardware ID and does not identify a physical computer.

The private key currently comes from the OS keyring through `ferry/utils/` and `ferry/keyring/`. Reopening the same key gives the same peer ID. Two programs using the same key are the same peer from libp2p's perspective. Two programs using different keys are distinct peers, even if they run on the same laptop.

This explains the testing problem. Starting a second process is not enough if both processes load the same keyring entry: they will claim one peer identity. Deleting or resetting a real keyring entry is also a poor testing technique because it risks losing a real identity and makes tests depend on the developer's machine. The code needs a seam that lets tests pass in a generated private key and a separate local config directory for each simulated peer.

There is a second identity relationship to enforce: registry authentication says which **user** made an RPC, but many RPCs also accept a **peer ID** in their request. The service must verify that this peer belongs to that user or is a group member with the required role. A valid bearer token does not authorize arbitrary peer IDs supplied by the caller.

### A group is shared; a local folder is not

A group ID identifies one logical shared namespace. Peer A might map group `G` to `/Users/a/Work/notes`; peer B might map the same `G` to `/tmp/ferry-b/notes`. The paths differ by design. If A sends its absolute path, B cannot use it and must never trust it as a destination.

Only a path relative to the group's local root should cross the wire, for example `docs/plan.md`. The receiver combines that relative path with B's configured root, rejects traversal or symlink escape, and writes only beneath that root. Keep local roots out of the registry snapshot except as local-only state.

## 3. Follow one complete flow before changing code

The best way to understand a project bug is to trace one user action from input to persistent state and back to the next runtime behavior. For every step, ask: who is the actor, what state changes, what can fail afterward, and what observable evidence proves the operation completed?

### Flow A: start Ferry and establish a usable local identity

`ferry/cmd/main.go` wires together a gRPC client, `PeerManager`, key, watcher, libp2p node, map-sync worker and CLI. The map-sync worker begins before the user logs in. `initPeer` in `ferry/cli/main.go` authenticates, reads the local peer ID and either registers that ID or checks ownership of an existing peer.

The required identity invariant is: **one running instance has one stable private key and one peer ID, and the authenticated user is allowed to operate that peer**. If key retrieval fails because the keyring is unavailable, Ferry must not silently replace identity with a new key. Otherwise the old device appears to have vanished and its registration, memberships and local history no longer match the running peer.

There are two concrete startup risks in this code. First, map sync attempts an authenticated snapshot before login has supplied usable tokens; failure is expected but the worker currently retries on its interval without an explicit logged-in state. Second, `initPeer` obtains an address through `Node.GetAddrsAndPort`, which chooses an address by list position and splits its string by indexes. The libp2p host listens on `0.0.0.0`; that is a bind address, not necessarily an address another machine can dial. A locally successful registration can therefore publish an unusable address.

When fixing this, define a startup order rather than adding more special cases: load config and key; authenticate; verify/register the peer; fetch one membership snapshot; reconcile configured local roots with that snapshot; then start watchers and connection attempts. On exit, cancel workers first, stop watchers and streams, close the host and gRPC connection, then close logging/database resources. That order prevents a producer from writing into a channel or connection that has already been closed.

### Flow B: create a group

Current `createGroup` asks for a name, creates the group in the registry, separately creates owner membership, then asks for a local directory, saves its config and updates the in-memory cache before starting a watcher.

The danger is not simply that there are many function calls. The calls cross two kinds of durable state: registry rows and local disk. Suppose group creation succeeds, membership creation fails, or the user gives an invalid folder after the registry rows were created. The user sees failure, but retrying may create a second group while the first remains. Conversely, a success message may be printed despite the local config or watcher not being usable.

The invariant is: **a created group has one deliberate initial owner membership, and the creating peer has a valid local root before it starts watching**. The registry can make group plus owner membership atomic in one service operation/transaction. Local filesystem state cannot participate in that same PostgreSQL transaction, so the client must validate the proposed directory first and handle a later local write failure as a recoverable partial outcome. Do not pretend a distributed transaction exists between PostgreSQL and the local disk.

The current server exposes `CreateGroup` and a generic `CreateGroupPeerMembership`; the latter accepts peer ID, group ID and role from the request. This gives the client the ability to ask for a role assignment the server should derive. In a correct design, group creation determines the owner peer through a server-validated relationship to the authenticated user, and generic callers cannot grant themselves `OWNER`.

### Flow C: invite a peer or request to join

An **invite** and a **join request** are opposite directions of the same pending relationship:

```text
Invite:       group member/owner A  -> invites peer B; B is recipient
Join request: peer B               -> asks to join G; authorized reviewer A is recipient
```

The registry should create a pending record with immutable group, type, sender and recipient. The sender/recipient must be derived or verified by the server. The CLI currently does lookups and membership checks before calling `CreateJoinRequest`, but that is not enough. Between a pre-check and insert, membership can change; another client can bypass the CLI; and the RPC itself accepts client-supplied sender, recipient, group and type. This is a classic **time-of-check/time-of-use** problem: an earlier check is not a durable authorization decision.

The invariant is: **the registry makes the authorization decision using the current database state at the point it creates the request**. For an invite, it verifies the actor can invite into that group, the recipient peer exists, the recipient is not a member and there is no conflicting pending request. For a join request, it verifies the sender peer, group and non-membership, then chooses the authorized reviewer. Duplicate prevention should be enforced by database constraints or a transaction, not only by a CLI lookup.

### Flow D: accept or reject

The current CLI reads a request, checks some fields, calls `UpdateJoinRequestStatus`, and on acceptance calls `CreateGroupPeerMembership` separately. Invitation accept checks the recipient but does not consistently check pending status or request type. Join accept checks request type and local role, but does not verify that this peer is the request's recipient. Reject paths similarly do not consistently bind the actor to the designated recipient/reviewer. Join acceptance then asks the existing reviewer for a local directory and saves it, even though the reviewer already has a local root; the newly joining peer should choose its own root on its own machine.

The dangerous failure is straightforward: status update succeeds and membership insert fails. Now the request says “accepted” but the peer is not a member. A retry can be rejected because the request is already final. The inverse race is also possible: two reviewers decide at once unless the database update claims the pending row conditionally.

The invariant is: **a request is decided exactly once by the authorized actor, and acceptance plus membership insertion either both commit or neither does**. Put this operation in one registry service/repository transaction. In that transaction, select/lock or conditionally update the row only if it is pending, verify request type and actor, insert the member role for the correct peer, and commit. Check that exactly one request row changed. A rejected request must never create membership.

After the server succeeds, the joining peer configures its own root, refreshes its snapshot, and only then starts its watcher. If saving the local root fails after server acceptance, report that the registry accepted the peer but local setup still needs repair; do not change the request back or make the existing reviewer choose the new peer's folder.

### Flow E: refresh snapshot, connect and start watching

`ferry/worker/map_sync/main.go` calls `GetPeerSyncSnapshot`, then calls `UpdatePeerGroup` and `UpdateGroups` separately. If local config loading fails after the peer-group map has already been replaced, the two structures can describe different snapshots. Readers may also observe the middle state. `PeerManager` in `ferry/peers/peer.go` contains shared maps; some methods return internal pointers/maps after releasing the lock, and several methods call a locking method while already holding the same `RWMutex`. A nested read lock may appear safe until a writer is queued, at which point the outer reader can block acquiring its second read lock while the writer waits for the outer lock to release.

The invariant is: **every reader sees one complete validated membership snapshot, and mutable state never escapes its synchronization boundary**. Build temporary maps from the entire response; validate required fields and local roots; then replace the complete manager state under one lock. Return copies for read APIs. Build a set of remote peer IDs from all groups, omit the local peer ID and deduplicate peers shared across groups.

There is also a direct startup behavior bug: `start` loads every saved local directory and starts a watcher even when `UpdateGroupPeerConfig` says that group is missing from the current membership snapshot. The log says the group is not ready, but execution still watches it. That lets stale local configuration produce outbound events for a group the registry no longer says this peer belongs to. Watcher startup should happen only for groups where both membership and local-root configuration are valid.

### Flow F: observe a local change and apply it remotely

The intended path is:

```text
file change
  -> watcher identifies (group, relative path, operation)
  -> sender reads a stable file version and creates a transfer message
  -> transport frames and sends that message
  -> receiver authenticates the peer/group relationship and validates data
  -> receiver writes safely and verifies bytes
  -> receiver acknowledges; retry is safe
```

The current watcher in `ferry/watcher/watcher.go` starts another goroutine reading the same fsnotify channels every time `WatchFile` is called. With two groups, either goroutine can consume an event and tag it with its own group ID. It sends absolute paths and can block forever on the event channel. There is no clean per-group stop or cancellation path. The current node then sends only a string formed from operation and absolute path. The transport uses JSON without framing; stream reads may split one write or combine multiple writes, so the receiver cannot infer messages from read boundaries. It only logs bytes.

The invariant for the first actual transfer should be narrow and testable: **a regular file create/update in one configured group arrives with identical bytes under the corresponding relative path on another member, and invalid input cannot write outside that peer's root**. Define a versioned envelope with group ID, operation ID, operation, relative path, byte count and cryptographic hash. Frame it with a length prefix or another explicit protocol. The receiver should enforce a maximum length, reject unsupported versions and paths, write to a temporary file under the root, verify exact byte count and hash, then atomically rename it into place. Acknowledgment and operation ID make retry behavior explicit. Remote writes need suppression or origin tracking so the watcher does not bounce the same change back.

Do not start with delete propagation or simultaneous edit resolution. A delete requires a rule for offline peers and missed events; simultaneous writes require a conflict policy. Implementing them before create/update works byte-for-byte expands the problem without proving the basic data path.

## 4. A bug is a broken invariant, not just a suspicious line

Use this table to connect the visible code problem to the user-visible consequence and the kind of test that can expose it.

| Area | What the current implementation does | Why it can fail | Evidence a fix must provide |
| --- | --- | --- | --- |
| Group/request authority | Group RPC handlers pass caller-supplied IDs, roles and statuses to repository methods; auth interceptor only establishes a user ID | A logged-in user can ask about or mutate resources belonging to another peer/group unless each handler scopes the operation | Cross-user and wrong-peer tests prove no unauthorized row is returned or changed |
| Request acceptance | CLI updates status and creates membership as separate calls | A partial commit creates accepted-without-member state; concurrent decisions can both pass old checks | Transaction test forces membership failure and proves request remains pending; parallel decisions produce exactly one success |
| Database representation | PostgreSQL stores enum names; domain uses integers. Snapshot query aggregates peers as JSONB while domain expects `[]Peer` | Direct scanning can fail or silently map values incorrectly; a snapshot can be empty or wrong even if SQL succeeded | Integration test reads actual stored enum/snapshot rows and verifies values or returns an explicit decode error |
| Local snapshot cache | Map sync updates peer-to-group map and groups separately; manager exposes pointers/maps | Connection/watcher goroutines can observe mixed state or race with mutation | A refresh is swapped as one value; tests and race detector exercise concurrent reads/refreshes |
| Peer dialing | `ConnectToPeers` continues when lookup returns `ErrNoConn`, which is exactly when it should dial; existing-connection condition is reversed | A new peer is skipped, while an already-connected peer may be retried and get duplicate stream work | Two host test starts disconnected, reaches connected once, then a second refresh adds no duplicate connection/stream |
| Peer address | Host binds wildcard and selected multiaddress is parsed by string position | Local bind address may not be remotely routable; address list order is not a contract | Address parsing is tested; loopback hosts connect from each other's actual advertised addresses; cross-network test later checks NAT/firewall |
| Watcher ownership | Each `WatchFile` starts a reader for shared fsnotify channels | Events can be consumed by the wrong goroutine and assigned the wrong group; repeated start adds readers | Concurrent two-root test proves each emitted event has the right group and clean stop terminates readers |
| File protocol | JSON payload is written to a byte stream with no frame; receiver just logs | TCP/libp2p streams do not preserve `Write` boundaries; no file bytes reach disk | Split/coalesced frame tests and exact byte/hash check on receiver |
| Local config | `SaveLocalDir` creates the selected directory; `GetLocalDirs` skips malformed files | A typo becomes a directory; broken config silently disappears and may look like missing membership | Invalid roots are rejected or explicitly confirmed; malformed config is reported with the affected group |
| Lifecycle | Workers, node, watcher, gRPC and event channel have distributed shutdown | Sends can block, stream callbacks can outlive owners, and channels may be closed while producers still run | Start/stop/restart test exits promptly without panic, blocked goroutine or leaked resource |

Two database details deserve special attention when learning this code. In `registry/internals/repository/group_repository.go`, `GetPeerSyncSnapshot` scans a JSONB aggregate directly into `[]domain.Peer`; `database/sql` does not automatically decode arbitrary JSON bytes into a slice of structs. Also, repository methods scan textual role/type/status values into integer-based domain enum fields in several places. Pick an explicit boundary: scan bytes and `json.Unmarshal`, or return relational rows and build the snapshot in Go; parse enum strings with exhaustive switches and fail on unknown values. These are data correctness issues, not mere type cleanup.

The auth interceptor in `registry/interceptor/auth_interceptor.go` exempts methods using substring matching on the full method name. That is fragile routing logic. More importantly, the interceptor's job is authentication; it should not be treated as resource authorization. Keep these concepts separate when reviewing every RPC.

## 5. How to test the whole thing without using two physical machines

The efficient loop is not “manually launch two clients and repeat every action after every code change.” It is a local test harness that gives you two actual peer identities, two folders and a predictable registry state. Use physical machines later to learn about NAT and real address reachability, not to debug request logic or framing.

### Why two processes may still be only one peer

The key fact is `peer ID = identity derived from private key`. Process count and peer count are different. With the current OS keyring setup, two processes under the same user may load the same key. They will then be one libp2p identity competing with itself. For a valid test, give peer A and peer B separate generated private keys. Give them separate peer managers and separate local config roots. They can share the same logical registry group ID, but they must not share their key, manager, config file or local folder.

The code is not yet cleanly injectable: `PeerManager` calls `utils.GetPeerId()` internally and local config uses `os.UserHomeDir()`. Refactor these dependencies before writing the end-to-end test. A small constructor that accepts peer ID/key and a config store rooted at a provided directory is enough; no elaborate dependency framework is needed.

### Build one reusable local test fixture

Make one helper responsible for setup and cleanup. Conceptually, it should:

1. Create a temporary root for the test and subdirectories `peer-a` and `peer-b`.
2. Generate two libp2p private keys, derive IDs, and assert that the IDs differ.
3. Start two libp2p hosts on loopback with ephemeral ports. Pass the generated keys to the hosts and use their actual listen addresses, not hardcoded ports.
4. Construct two separate peer managers and seed each with the same group/member snapshot. For A, only A's member record has A's local root; for B, only B's member record has B's local root.
5. Attach cleanup to the test so contexts are cancelled, watchers stopped, streams closed and hosts closed even when an assertion fails.

That fixture makes the test fast and repeatable. It also lets failures say exactly which boundary is wrong: group snapshot, address/dial, stream framing, watcher routing or receiver apply.

### Grow the tests in the order that narrows failure causes

**Test 1: identity.** Reusing key A yields the same peer ID. Key B yields a different ID. This catches accidental coupling to a machine identity and gives every later test stable peer records.

**Test 2: connection.** Connect A and B directly over loopback using their actual addresses. Assert both sides see the expected remote ID. Call the connection refresh twice and assert the second pass does not create duplicate streams. Add a third candidate peer that is unreachable and verify the worker stays responsive and retries according to policy.

**Test 3: message framing.** Before transferring files, send two small messages over one stream, then send one message in deliberately small writes. The receiver must decode the exact messages. This proves the protocol understands stream bytes rather than assuming one read equals one write.

**Test 4: group routing.** Give each peer two groups and two temp roots. Trigger a filesystem event under one root. Assert the event has the correct group ID and a relative path. Trigger events under both roots close together to catch cross-reader attribution. Start and stop the watcher twice to catch duplicate readers and lifecycle bugs.

**Test 5: file create/update.** A creates a small regular file. The test waits for transfer acknowledgment or a bounded condition, then reads B's corresponding relative path and compares the bytes and hash. Update the file and repeat. Reverse direction. Make the received write visible to the watcher and verify it does not create an infinite echo.

**Test 6: rejection/safety.** Try an absolute path, `../escape`, symlink escape, wrong group, unsupported file, excessive size, bad hash and truncated frame. For each case, assert the receiver rejects it and an outside-root sentinel file remains unchanged. Also assert an existing destination remains intact after a partial/corrupt transfer.

**Test 7: lifecycle and recovery.** Stop A while B is waiting on a stream; cancel while a send is blocked; restart with the same key; disconnect and reconnect. Every worker should exit or recover within a bounded timeout, with no panic, duplicate stream or silently stuck sync state.

Do not make filesystem watcher timing the only way to test the protocol. Keep lower-level tests that call the send/apply path directly with controlled messages, then add one integration test that includes fsnotify. Otherwise a flaky notification can obscure a deterministic framing or receiver bug.

### Test registry state as real database behavior

Registry tests need PostgreSQL because SQL constraints, enum types, transaction rollback, and JSONB behavior are exactly where some of the current risks live. Use a disposable database/schema, apply the repository migrations, and seed users/peers/groups through known setup helpers. Avoid mocking the repository for tests whose purpose is to prove SQL authorization or atomicity.

Create a small scenario with users U1/U2 and peers A/B/C:

1. Register A under U1 and B under U2. Try to retrieve or mutate A as U2. The server must deny this even if U2 supplies A's peer ID.
2. Create group G with A as owner. Query persisted rows: exactly one group and one owner membership should exist.
3. Have A invite B. Verify the row's group, sender, recipient, type and pending status. Try inviting as unrelated C, inviting an already-member peer, and creating a duplicate pending request.
4. Have B request to join G in a separate scenario. Verify the server selected the reviewer; do not trust a caller-selected recipient.
5. Try accepting as C, with the wrong command/type, and after the request is final. Every attempt must leave rows unchanged.
6. Force membership insertion to fail during acceptance. Verify request status is still pending. Then allow insertion and accept once; assert the request is accepted and B has exactly one member row.
7. Launch two concurrent decisions for the same request. Exactly one may win.
8. Fetch snapshots for A and B. Verify both see G and its members; unrelated C does not see it. This test should exercise real enum conversion and peer JSON decoding.

These scenarios give much stronger feedback than manually eyeballing printed request lists. Keep assertions on both RPC results and database state, since an API response can be right while the committed rows are wrong, or vice versa.

### Existing tests: what they do and do not show

The repository currently has only a few exploratory tests. `ferry/keyring/keyring_test.go` and `ferry/tests/token_test.go` read from the developer's real keyring and log token values. `ferry/tcp/tcp_test.go` starts hosts but its connection/send experiment is commented out; `GetConnectedPeers` closes the returned channel immediately while leaving its network notification callback registered, so a later connect can send to a closed channel. `ferry/watcher/watcher_test.go` is commented out. Most registry packages have no test files. The last `go test ./...` run passed in both modules, but that establishes a build/smoke baseline, not end-to-end correctness. Replace real keyring reads and secret logs before treating these tests as safe or deterministic.

Useful commands once tests are isolated:

```sh
(cd ferry && go test ./...)
(cd registry && go test ./...)
(cd ferry && go test -race ./peers ./watcher ./tcp)
```

Run the race detector after adding actual concurrent-state tests; it can identify unsynchronized memory access, but it cannot prove request authorization, SQL atomicity, correct paths or delivered file bytes.

## 6. A learning and implementation route that builds understanding

The route below orders work by dependency. It keeps each step small enough that the tests teach one concept before the next one adds complexity.

### Step 1 — Learn the control-plane state model

Read the migrations first, then `registry/internals/domain/`, then `group_repository.go` and `group_service.go`. Draw the core records: users own peers; groups have memberships; membership requests point to sender, recipient and group. Decide the exact meaning of owner/admin/member and invite/join request before changing handlers. Write a table for every RPC: authenticated user, acting peer, required membership/role, allowed request type and allowed current status.

Why first? A sync protocol cannot be safe if the registry cannot reliably say who is allowed to receive a group's data. Tests for this layer also teach transactions, constraints, SQL row counts, enum conversion and gRPC status mapping.

**Done means:** group creation, invite, join, accept and reject have explicit server-side authorization; acceptance is atomic; snapshots contain the correct groups/peers; negative and concurrent cases are tested against PostgreSQL.

### Step 2 — Make identity and state injection possible

Read `ferry/keyring/`, `ferry/utils/`, `ferry/config/` and `ferry/peers/`. Replace hidden global assumptions with explicit construction inputs: key/peer ID, local config root, clients and context. Do not over-engineer interfaces; make just the external dependencies replaceable in tests. Return copies from manager reads and provide one method to replace a complete snapshot.

Why now? Without this, a two-peer test has to manipulate the developer's keyring and home directory. That makes test results depend on machine state and makes peer A/B difficult to reason about. Injection gives the tests stable identities and makes the local state ownership visible in the code.

**Done means:** a unit test can build managers for A and B with different keys/config directories, and tests never access the real keyring or home folder.

### Step 3 — Fix watcher and peer lifecycle before file transfer

Read `ferry/watcher/watcher.go`, `ferry/tcp/libp2p.go` and the rest of `ferry/peers/peer.go`. Choose one watcher event loop that routes paths through an explicit root-to-group map. Make event delivery cancellable. Give each connection/stream one owner and remove it when it closes. Correct the inverted `ErrNoConn` branch, skip self, deduplicate peers, use contexts instead of `context.Background()`, and define reconnect/backoff.

Why before transfer? If events are assigned to the wrong group or streams are duplicated/leaked, transfer failures will look random. A clean two-host connect test isolates this layer before payload correctness is introduced.

**Done means:** two generated identities connect once, two-group events are attributed correctly, cancellation closes watchers/streams/hosts, and repeated refresh/start does not multiply readers or connections.

### Step 4 — Implement one create/update file transfer

Specify the wire envelope and framing before extending `chunker/`. Transfer one ordinary file with bounded size, relative path, operation ID and hash. Use a temporary file and atomic rename on receipt. Add acknowledgments and idempotent retries. Test framing separately from filesystem notification, then connect them in the two-peer integration test.

Why not start with “sync a directory”? A directory introduces startup manifests, deletes, renames, ignores, permissions, conflict policy and large-file resume all at once. One correct file transfer gives a concrete foundation for those later semantics.

**Done means:** create and update go both directions with byte/hash equality; malformed frames and unsafe paths are rejected; failed transfers do not corrupt an existing file or escape the root.

### Step 5 — Recover from offline changes and define conflicts

Filesystem notifications are not a durable log. A process can be stopped, the OS can coalesce events, and a peer can disconnect after a change. Add a startup scan/manifest comparison so restart can discover missed creates/updates. Then decide semantics for delete, rename, symlink, ignore rules, permissions, concurrent edits and large files. Keep these as explicit product rules. For simultaneous edits, for example, decide whether to preserve conflict copies or require user choice; do not let message arrival order silently become “last writer wins.”

**Done means:** restart, disconnect, missed notification and simultaneous-edit cases have expected outcomes written down and tests that prove them.

### Step 6 — Make it reproducible for another developer

After the core works, document local database/certificate setup, config locations, startup/shutdown and the supported network model. Add a root script or Go workspace, CI for both modules, migration upgrade/rollback checks, secret redaction and safe defaults. These matter for delivery but should not distract from proving the core behavior first.

**Done means:** a new checkout can run the same deterministic registry and two-peer tests, and a user can distinguish “connected” from “fully synchronized.”

## 7. The next concrete work session

To turn the guide into code without jumping between unrelated problems, use this sequence:

1. Add injectable key and config-root constructors; replace the keyring-reading test paths and stop logging credentials.
2. Add the registry scenario fixture and first cover the most consequential state bug: authorized atomic request acceptance/rejection plus coherent group-owner membership.
3. Correct snapshot decoding from real PostgreSQL values and make local cache replacement one atomic operation.
4. Add a two-host loopback test and use it to fix connection selection, duplicate dialing and shutdown.
5. Replace the event-only payload with framed create/update transfer, then prove bytes at the other peer's temporary root.

After each step, run only the focused test first, then the relevant module suite. Keep one small manual two-machine test for the point where loopback cannot answer the question: whether your advertised address is actually reachable through your networks/firewall/NAT. That is a later network validation, not the normal development loop.

## 8. Reading map by question

Use this as a route through the code when you have a specific question, rather than reading every file linearly.

| Question | Trace these files in order |
| --- | --- |
| How does login identity reach later RPCs? | `ferry/cli/main.go` → `ferry/cli/auth_tokens.go` → `ferry/keyring/keyring.go` → `registry/interceptor/auth_interceptor.go` → `registry/internals/server/auth/auth_service.go` |
| Who owns a peer ID? | `ferry/utils/utils.go` → `ferry/keyring/keyring.go` → `ferry/cli/main.go:initPeer` → `registry/internals/server/peer/peer_service.go` → `registry/internals/repository/peer_repository.go` |
| How does a group become visible to a peer? | `ferry/cli/main.go:createGroup` → `registry/internals/server/group/group_service.go` → `registry/internals/repository/group_repository.go` → membership migrations → `ferry/worker/map_sync/main.go` |
| How does a filesystem change reach the network? | `ferry/watcher/watcher.go` → `ferry/types/event.go` → `ferry/cmd/main.go` → `ferry/tcp/libp2p.go` → `ferry/peers/peer.go` |
| What currently happens to received data? | `ferry/tcp/libp2p.go:handleStream` → `readData` (it logs bytes; there is no receiver/apply path yet) |
| Where should file transfer be built? | Define message types near `ferry/types/`; frame/read/write in the active transport; validate and apply into the local group root in a separate receiver/apply component; test those pieces before tying them to fsnotify |
