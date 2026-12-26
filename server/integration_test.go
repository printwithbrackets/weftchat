package main

import (
	"crypto/ed25519"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"path/filepath"
	"sync"
	"testing"
	"time"

	weftnet "github.com/printwithbrackets/weft-net/bindings/go"
)

// ---------------------------------------------------------------------------
// Test harness: a real weft-net server on a loopback UDP port, and real
// weft-net clients speaking the application protocol over actual sockets.
// ---------------------------------------------------------------------------

func freeUDPPort(t *testing.T) int {
	t.Helper()
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("reserve port: %v", err)
	}
	defer pc.Close()
	return pc.LocalAddr().(*net.UDPAddr).Port
}

type testServer struct {
	srv  *Server
	port int
}

func startTestServer(t *testing.T) *testServer {
	t.Helper()
	dir := t.TempDir()
	store, err := OpenStore(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatalf("store: %v", err)
	}
	t.Cleanup(func() { store.Close() })

	ident, err := LoadOrCreateIdentity(filepath.Join(dir, "id.key"))
	if err != nil {
		t.Fatalf("identity: %v", err)
	}

	port := freeUDPPort(t)
	cfg := Config{Bind: "127.0.0.1", Port: port, DataDir: dir, Name: "test", MaxConnections: 64}
	srv, err := NewServer(cfg, store, ident)
	if err != nil {
		t.Fatalf("server: %v", err)
	}
	t.Cleanup(srv.Close)
	go srv.Run()
	return &testServer{srv: srv, port: port}
}

type testClient struct {
	t      *testing.T
	c      *weftnet.Client
	peer   weftnet.PeerID
	queued []weftnet.Event
}

func dialTestClient(t *testing.T, port int) *testClient {
	t.Helper()
	cfg := weftnet.NewConfig()
	cfg.ChannelCount = 4
	c, err := weftnet.NewClient(cfg)
	if err != nil {
		t.Fatalf("client: %v", err)
	}
	t.Cleanup(c.Close)
	peer, err := c.Connect("127.0.0.1", uint16(port))
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	tc := &testClient{t: t, c: c, peer: peer}

	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		ev, ok := c.PollEvent(100 * time.Millisecond)
		if !ok {
			continue
		}
		if ev.Type == weftnet.EventConnected {
			return tc
		}
		if ev.Type == weftnet.EventConnectFailed {
			t.Fatalf("connect failed: %v", ev.DisconnectReason)
		}
	}
	t.Fatal("timed out waiting for CONNECTED")
	return nil
}

func (tc *testClient) sendJSON(channel uint8, f map[string]any) {
	tc.t.Helper()
	data, err := json.Marshal(f)
	if err != nil {
		tc.t.Fatalf("marshal: %v", err)
	}
	if err := tc.c.Send(tc.peer, channel, weftnet.ReliableOrdered, data); err != nil {
		tc.t.Fatalf("send: %v", err)
	}
}

// nextEvent returns the next event, draining the small backlog first.
func (tc *testClient) nextEvent(timeout time.Duration) (weftnet.Event, bool) {
	if len(tc.queued) > 0 {
		ev := tc.queued[0]
		tc.queued = tc.queued[1:]
		return ev, true
	}
	return tc.c.PollEvent(timeout)
}

// waitFrame waits for a JSON frame with type want, keeping other frames for
// later waits. Non-DATA events are ignored.
func (tc *testClient) waitFrame(want string, timeout time.Duration) map[string]any {
	tc.t.Helper()
	deadline := time.Now().Add(timeout)
	for {
		// Prefer already-queued frames so a stale backlog cannot hide a
		// frame that has arrived.
		for i, ev := range tc.queued {
			if ev.Type != weftnet.EventData {
				continue
			}
			var f map[string]any
			if err := json.Unmarshal(ev.Data, &f); err != nil {
				continue
			}
			if f["t"] == want {
				tc.queued = append(tc.queued[:i], tc.queued[i+1:]...)
				return f
			}
		}
		remaining := time.Until(deadline)
		if remaining <= 0 {
			tc.t.Fatalf("timed out waiting for frame %q", want)
		}
		ev, ok := tc.c.PollEvent(minDur(remaining, 100*time.Millisecond))
		if !ok {
			continue
		}
		if ev.Type == weftnet.EventData {
			tc.queued = append(tc.queued, ev)
		}
	}
}

// waitDataChannel waits for a DATA event on a specific channel.
func (tc *testClient) waitDataChannel(channel uint8, timeout time.Duration) weftnet.Event {
	tc.t.Helper()
	deadline := time.Now().Add(timeout)
	for {
		for i, ev := range tc.queued {
			if ev.Type == weftnet.EventData && ev.Channel == channel {
				tc.queued = append(tc.queued[:i], tc.queued[i+1:]...)
				return ev
			}
		}
		remaining := time.Until(deadline)
		if remaining <= 0 {
			tc.t.Fatalf("timed out waiting for DATA on channel %d", channel)
		}
		ev, ok := tc.c.PollEvent(minDur(remaining, 100*time.Millisecond))
		if !ok {
			continue
		}
		if ev.Type == weftnet.EventData {
			tc.queued = append(tc.queued, ev)
		}
	}
}

// waitVoiceStateCount waits for a voice_state frame listing exactly n members
// and returns those members.
func (tc *testClient) waitVoiceStateCount(n int, timeout time.Duration) []any {
	tc.t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		f := tc.waitFrame("voice_state", time.Until(deadline))
		members := f["members"].([]any)
		if len(members) == n {
			return members
		}
	}
	tc.t.Fatalf("timed out waiting for voice_state with %d members", n)
	return nil
}

func minDur(a, b time.Duration) time.Duration {
	if a < b {
		return a
	}
	return b
}

type session struct {
	tc       *testClient
	username string
	token    string
	userID   int64
	guilds   []any
}

func (tc *testClient) register(username, password string) *session {
	tc.t.Helper()
	nonce := randomHex(32)
	tc.sendJSON(channelControl, map[string]any{
		"t": "hello", "v": 1, "mode": "register",
		"username": username, "password": password, "client_nonce": nonce,
	})
	f := tc.waitFrame("hello_ok", 5*time.Second)
	return validateHello(tc.t, f, username, nonce)
}

func validateHello(t *testing.T, f map[string]any, username, clientNonce string) *session {
	t.Helper()
	srvInfo := f["server"].(map[string]any)
	pub, err := hex.DecodeString(srvInfo["pubkey"].(string))
	if err != nil || len(pub) != ed25519.PublicKeySize {
		t.Fatalf("bad server pubkey: %v", err)
	}
	sig, err := hex.DecodeString(srvInfo["signature"].(string))
	if err != nil {
		t.Fatalf("bad signature hex: %v", err)
	}
	serverNonce := srvInfo["server_nonce"].(string)
	msg := transcript(clientNonce, serverNonce, username)
	if !ed25519.Verify(pub, []byte(msg), sig) {
		t.Fatalf("server signature did not verify")
	}
	user := f["user"].(map[string]any)
	return &session{
		username: username,
		token:    f["token"].(string),
		userID:   int64(user["id"].(float64)),
		guilds:   f["guilds"].([]any),
	}
}

func channelIDByName(t *testing.T, guilds []any, guildName, channelName string) int64 {
	t.Helper()
	for _, g := range guilds {
		gm := g.(map[string]any)
		if gm["name"] != guildName {
			continue
		}
		for _, ch := range gm["channels"].([]any) {
			cm := ch.(map[string]any)
			if cm["name"] == channelName {
				return int64(cm["id"].(float64))
			}
		}
	}
	t.Fatalf("channel %q not found in guild %q", channelName, guildName)
	return 0
}

// ---------------------------------------------------------------------------

func TestAuthChatHistoryAndVoice(t *testing.T) {
	ts := startTestServer(t)

	aliceTC := dialTestClient(t, ts.port)
	alice := aliceTC.register("alice", "correct horse battery")
	if alice.userID == 0 || alice.token == "" {
		t.Fatal("registration did not return a user id and token")
	}
	generalID := channelIDByName(t, alice.guilds, "Home", "general")
	loungeID := channelIDByName(t, alice.guilds, "Home", "Lounge")

	bobTC := dialTestClient(t, ts.port)
	bob := bobTC.register("bob", "another good password")
	if bob.userID == alice.userID {
		t.Fatal("two registrations returned the same user id")
	}

	// Alice's presence should reach Bob (and vice versa).
	presence := bobTC.waitFrame("presence", 5*time.Second)
	if presence["status"] != "online" {
		t.Fatalf("unexpected presence: %v", presence)
	}

	// Alice sends a message; Bob must receive it on CHAT.
	aliceTC.sendJSON(channelChat, map[string]any{
		"t": "send", "nonce": "n-1", "channel_id": generalID, "body": "hello bob",
	})
	msg := bobTC.waitFrame("msg", 5*time.Second)
	if msg["body"] != "hello bob" {
		t.Fatalf("body = %v", msg["body"])
	}
	if int64(msg["channel_id"].(float64)) != generalID {
		t.Fatalf("wrong channel id: %v", msg["channel_id"])
	}

	// The sender gets its own echo with the nonce intact.
	echo := aliceTC.waitFrame("msg", 5*time.Second)
	if echo["nonce"] != "n-1" {
		t.Fatalf("sender echo lost its nonce: %v", echo)
	}

	// History is readable by another guild member.
	bobTC.sendJSON(channelChat, map[string]any{"t": "history", "channel_id": generalID, "limit": 10})
	hist := bobTC.waitFrame("history", 5*time.Second)
	msgs := hist["messages"].([]any)
	if len(msgs) != 1 || msgs[0].(map[string]any)["body"] != "hello bob" {
		t.Fatalf("history = %v", hist["messages"])
	}

	// A user who is not a member cannot read the channel.
	malloryTC := dialTestClient(t, ts.port)
	malloryTC.register("mallory", "yet another password")
	malloryTC.sendJSON(channelChat, map[string]any{"t": "history", "channel_id": generalID})
	// Mallory is auto-joined to Home, so this should actually succeed; use a
	// channel id that does not exist to exercise the error path instead.
	malloryTC.waitFrame("history", 5*time.Second)
	malloryTC.sendJSON(channelChat, map[string]any{"t": "history", "channel_id": 999999})
	if e := malloryTC.waitFrame("error", 5*time.Second); e["code"] != "not_member" {
		t.Fatalf("expected not_member, got %v", e)
	}

	// Voice: both join the Lounge, Alice sends an Opus-shaped frame, Bob
	// receives it byte-for-byte on the VOICE channel.
	aliceTC.sendJSON(channelControl, map[string]any{"t": "join_voice", "channel_id": loungeID})
	aliceTC.waitVoiceStateCount(1, 5*time.Second)
	bobTC.sendJSON(channelControl, map[string]any{"t": "join_voice", "channel_id": loungeID})
	bobTC.waitVoiceStateCount(2, 5*time.Second)

	frame := make([]byte, 10+40)
	frame[0] = 1 // version
	frame[1] = 0 // audio
	frame[2] = byte(alice.userID >> 24)
	frame[3] = byte(alice.userID >> 16)
	frame[4] = byte(alice.userID >> 8)
	frame[5] = byte(alice.userID)
	frame[6], frame[7], frame[8], frame[9] = 0, 0, 0, 1
	for i := 10; i < len(frame); i++ {
		frame[i] = byte(i)
	}
	if err := aliceTC.c.Send(aliceTC.peer, channelVoice, weftnet.Unreliable, frame); err != nil {
		t.Fatalf("voice send: %v", err)
	}
	got := bobTC.waitDataChannel(channelVoice, 5*time.Second)
	if len(got.Data) != len(frame) {
		t.Fatalf("voice frame length %d, want %d", len(got.Data), len(frame))
	}
	for i := range frame {
		if got.Data[i] != frame[i] {
			t.Fatalf("voice frame differs at byte %d", i)
		}
	}

	// Alice leaves; Bob sees a voice_state with only himself left.
	aliceTC.sendJSON(channelControl, map[string]any{"t": "leave_voice"})
	members := bobTC.waitVoiceStateCount(1, 5*time.Second)
	if int64(members[0].(map[string]any)["user_id"].(float64)) != bob.userID {
		t.Fatalf("remaining member = %v, want bob", members[0])
	}
}

func TestResumeTokenAndBadPassword(t *testing.T) {
	ts := startTestServer(t)

	tc := dialTestClient(t, ts.port)
	s := tc.register("carol", "a password that is long")
	tc.c.Close()

	tc2 := dialTestClient(t, ts.port)
	nonce := randomHex(32)
	tc2.sendJSON(channelControl, map[string]any{
		"t": "hello", "v": 1, "mode": "resume", "token": s.token, "client_nonce": nonce,
	})
	f := tc2.waitFrame("hello_ok", 5*time.Second)
	if f["user"].(map[string]any)["username"] != "carol" {
		t.Fatalf("resume returned wrong user: %v", f["user"])
	}

	tc3 := dialTestClient(t, ts.port)
	tc3.sendJSON(channelControl, map[string]any{
		"t": "hello", "v": 1, "mode": "login", "username": "carol",
		"password": "wrong", "client_nonce": randomHex(32),
	})
	e := tc3.waitFrame("error", 5*time.Second)
	if e["code"] != "bad_password" || e["fatal"] != true {
		t.Fatalf("expected fatal bad_password, got %v", e)
	}
}

func TestDuplicateUsernameRejected(t *testing.T) {
	ts := startTestServer(t)
	a := dialTestClient(t, ts.port)
	a.register("dave", "password number one")

	b := dialTestClient(t, ts.port)
	b.sendJSON(channelControl, map[string]any{
		"t": "hello", "v": 1, "mode": "register", "username": "Dave",
		"password": "password number two", "client_nonce": randomHex(32),
	})
	e := b.waitFrame("error", 5*time.Second)
	if e["code"] != "username_taken" {
		t.Fatalf("expected username_taken (case-insensitive), got %v", e)
	}
}

func TestConcurrentLoginsDoNotStallStore(t *testing.T) {
	ts := startTestServer(t)

	// A watchdog hammers the store the way /healthz does. If any code path
	// holds the single SQLite connection while waiting on the server mutex,
	// these calls queue up and the watchdog fires.
	stop := make(chan struct{})
	watchdogErr := make(chan error, 1)
	go func() {
		for {
			select {
			case <-stop:
				return
			default:
			}
			done := make(chan error, 1)
			go func() {
				_, err := ts.srv.store.UserCount()
				done <- err
			}()
			select {
			case err := <-done:
				if err != nil {
					select {
					case watchdogErr <- err:
					default:
					}
					return
				}
			case <-time.After(3 * time.Second):
				select {
				case watchdogErr <- errors.New("UserCount blocked for 3s"):
				default:
				}
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
	}()
	defer close(stop)

	const n = 4
	sessions := make([]*session, 0, n)
	clients := make([]*testClient, 0, n)
	for i := 0; i < n; i++ {
		tc := dialTestClient(t, ts.port)
		s := tc.register(fmt.Sprintf("user%d", i), "concurrent login password")
		sessions = append(sessions, s)
		clients = append(clients, tc)
		// Each login also creates the guild/DM list; keep the watchdog fed.
		time.Sleep(5 * time.Millisecond)
	}

	// Everyone talks at once; recipientsFor and presence both run here.
	generalID := channelIDByName(t, sessions[0].guilds, "Home", "general")
	var wg sync.WaitGroup
	for i := range sessions {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			for j := 0; j < 3; j++ {
				clients[i].sendJSON(channelChat, map[string]any{
					"t": "send", "channel_id": generalID, "body": "hi",
				})
			}
		}(i)
	}
	wg.Wait()

	// The relay must still deliver after the burst: every session should see
	// someone else's message (its own echo counts too).
	for _, tc := range clients {
		tc.waitFrame("msg", 10*time.Second)
	}

	select {
	case err := <-watchdogErr:
		t.Fatalf("store stalled during concurrent logins: %v", err)
	default:
	}
}

func TestCreateChannelAndDM(t *testing.T) {
	ts := startTestServer(t)
	aliceTC := dialTestClient(t, ts.port)
	alice := aliceTC.register("alice2", "password number one")
	guildID := int64(alice.guilds[0].(map[string]any)["id"].(float64))

	bobTC := dialTestClient(t, ts.port)
	bobTC.register("bob2", "password number two")

	aliceTC.sendJSON(channelControl, map[string]any{
		"t": "create_channel", "guild_id": guildID, "name": "Memes And Cats", "kind": "text",
	})
	created := aliceTC.waitFrame("channel_created", 5*time.Second)
	ch := created["channel"].(map[string]any)
	if ch["name"] != "memes-and-cats" {
		t.Fatalf("channel name = %v, want memes-and-cats", ch["name"])
	}
	// Bob is a guild member, so he sees it too.
	if got := bobTC.waitFrame("channel_created", 5*time.Second); got["channel"].(map[string]any)["id"] != ch["id"] {
		t.Fatalf("bob saw a different channel: %v", got)
	}

	aliceTC.sendJSON(channelControl, map[string]any{"t": "dm_open", "username": "bob2"})
	dm := aliceTC.waitFrame("dm_opened", 5*time.Second)
	dmCh := dm["channel"].(map[string]any)
	if dmCh["kind"] != "dm" || dmCh["peer"].(map[string]any)["username"] != "bob2" {
		t.Fatalf("bad dm channel: %v", dmCh)
	}
	// Bob is told about the new DM too.
	bobTC.waitFrame("dm_opened", 5*time.Second)

	// DM messages reach only the peer, and history works there.
	aliceTC.sendJSON(channelChat, map[string]any{
		"t": "send", "channel_id": int64(dmCh["id"].(float64)), "body": "psst",
	})
	dmMsg := bobTC.waitFrame("msg", 5*time.Second)
	if dmMsg["body"] != "psst" {
		t.Fatalf("dm body = %v", dmMsg["body"])
	}
}
