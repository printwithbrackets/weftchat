package main

import (
	"encoding/json"
	"errors"
	"log"
	"regexp"
	"strings"
	"sync"
	"time"

	weftnet "github.com/printwithbrackets/weft-net/bindings/go"
)

var (
	errUsernameTaken = errors.New("username taken")
	errBadUsername   = errors.New("bad username")
	errBadPassword   = errors.New("bad password")
	errRateLimited   = errors.New("rate limited")
)

var usernameRE = regexp.MustCompile(`^[a-zA-Z0-9_.-]{2,32}$`)

const (
	maxBodyBytes      = 4000
	maxVoicePayload   = 400
	helloTimeout      = 15 * time.Second
	chatBurst         = 5.0
	chatRefillPerSec  = 1.0
	voiceBurst        = 100.0
	voiceRefillPerSec = 100.0
	sessionTTL        = 30 * 24 * time.Hour
	outQueueSize      = 512
)

// outbound is one queued frame for a client's writer goroutine. Voice frames
// bypass this queue (they are unreliable and must never wait behind chat).
type outbound struct {
	channel    uint8
	delivery   weftnet.Delivery
	data       []byte
	closeAfter bool
}

type tokenBucket struct {
	tokens float64
	last   time.Time
	rate   float64
	burst  float64
}

func newBucket(rate, burst float64) tokenBucket {
	return tokenBucket{tokens: burst, rate: rate, burst: burst, last: time.Now()}
}

func (b *tokenBucket) allow(n float64) bool {
	now := time.Now()
	b.tokens += now.Sub(b.last).Seconds() * b.rate
	if b.tokens > b.burst {
		b.tokens = b.burst
	}
	b.last = now
	if b.tokens < n {
		return false
	}
	b.tokens -= n
	return true
}

type Client struct {
	srv  *Server
	peer weftnet.PeerID

	// Guarded by srv.mu.
	user    *userRow
	authed  bool
	voiceCh int64 // 0 = not in voice
	out     chan outbound
	done    chan struct{}
	closed  bool

	chatBucket  tokenBucket
	voiceBucket tokenBucket
	lastTyping  time.Time
	helloTimer  *time.Timer
}

func (c *Client) sendJSON(channel uint8, f *outFrame) {
	data, err := json.Marshal(f)
	if err != nil {
		log.Printf("marshal: %v", err)
		return
	}
	c.enqueue(outbound{channel: channel, delivery: weftnet.ReliableOrdered, data: data})
}

func (c *Client) sendJSONClose(channel uint8, f *outFrame) {
	data, err := json.Marshal(f)
	if err != nil {
		return
	}
	c.enqueue(outbound{channel: channel, delivery: weftnet.ReliableOrdered, data: data, closeAfter: true})
}

func (c *Client) enqueue(o outbound) {
	c.srv.mu.Lock()
	if c.closed {
		c.srv.mu.Unlock()
		return
	}
	// Non-blocking send while holding the lock is deliberate: it closes the
	// race where a disconnect marks the client closed between the check and
	// the send. The send never blocks, so holding the mutex is cheap.
	select {
	case c.out <- o:
		c.srv.mu.Unlock()
	default:
		c.srv.mu.Unlock()
		// A client that cannot keep up with 512 queued frames is not going
		// to recover; dropping it is kinder than unbounded memory growth.
		log.Printf("peer %d outbound queue full; disconnecting", c.peer)
		c.srv.kick(c.peer)
	}
}

func (c *Client) writeLoop() {
	for {
		select {
		case <-c.done:
			return
		case o := <-c.out:
			if err := c.srv.ep.Send(c.peer, o.channel, o.delivery, o.data); err != nil {
				log.Printf("send to peer %d: %v", c.peer, err)
				return
			}
			if o.closeAfter {
				c.srv.ep.Disconnect(c.peer)
				return
			}
		}
	}
}

func (c *Client) fail(code, msg string) {
	c.sendJSONClose(channelControl, &outFrame{T: "error", Code: code, Message: msg, Fatal: true})
}

// Server is the relay. It owns the weft-net endpoint, the SQLite store and
// all in-memory presence/voice state.
type Server struct {
	ep    *weftnet.Server
	store *Store
	ident *Identity
	cfg   Config
	start time.Time

	mu      sync.Mutex
	pending map[weftnet.PeerID]*Client
	clients map[weftnet.PeerID]*Client
	byUser  map[int64]*Client
	voice   map[int64]map[int64]struct{} // channel id -> user ids
	inVoice map[int64]int64              // user id -> channel id

	stop chan struct{}
}

func NewServer(cfg Config, store *Store, ident *Identity) (*Server, error) {
	wnCfg := weftnet.NewConfig()
	wnCfg.ChannelCount = 4
	wnCfg.MaxConnections = uint32(cfg.MaxConnections)
	wnCfg.ServerName = cfg.Name
	wnCfg.RecvWindowBytes = 32768
	// Voice is bursty; the global limiter must not throttle audio. Per-user
	// limits are enforced in the application layer instead.
	wnCfg.MaxSendBytesPerSec = 0

	ep, err := weftnet.NewServer(cfg.Bind, uint16(cfg.Port), wnCfg)
	if err != nil {
		return nil, err
	}

	s := &Server{
		ep:      ep,
		store:   store,
		ident:   ident,
		cfg:     cfg,
		start:   time.Now(),
		pending: make(map[weftnet.PeerID]*Client),
		clients: make(map[weftnet.PeerID]*Client),
		byUser:  make(map[int64]*Client),
		voice:   make(map[int64]map[int64]struct{}),
		inVoice: make(map[int64]int64),
		stop:    make(chan struct{}),
	}
	return s, nil
}

func (s *Server) Close() {
	close(s.stop)
	s.ep.Close()
}

func (s *Server) Run() {
	for {
		select {
		case <-s.stop:
			return
		default:
		}
		ev, ok := s.ep.PollEvent(200 * time.Millisecond)
		if !ok {
			continue
		}
		switch ev.Type {
		case weftnet.EventConnected:
			s.onConnected(ev)
		case weftnet.EventDisconnected:
			s.onDisconnected(ev.Peer)
		case weftnet.EventData:
			s.onData(ev)
		case weftnet.EventConnectFailed:
			// Servers do not dial out.
		}
	}
}

func (s *Server) onConnected(ev weftnet.Event) {
	c := &Client{
		srv:         s,
		peer:        ev.Peer,
		out:         make(chan outbound, outQueueSize),
		done:        make(chan struct{}),
		chatBucket:  newBucket(chatRefillPerSec, chatBurst),
		voiceBucket: newBucket(voiceRefillPerSec, voiceBurst),
	}
	c.helloTimer = time.AfterFunc(helloTimeout, func() {
		s.mu.Lock()
		authed := c.authed
		s.mu.Unlock()
		if !authed {
			log.Printf("peer %d never authenticated; dropping", c.peer)
			s.ep.Disconnect(c.peer)
		}
	})

	s.mu.Lock()
	s.pending[ev.Peer] = c
	s.mu.Unlock()

	go c.writeLoop()
	log.Printf("peer %d connected from %s:%d", ev.Peer, ev.FromHost, ev.FromPort)
}

func (s *Server) onDisconnected(peer weftnet.PeerID) {
	s.mu.Lock()
	c := s.clients[peer]
	if c == nil {
		c = s.pending[peer]
	}
	if c == nil {
		s.mu.Unlock()
		return
	}
	delete(s.pending, peer)
	delete(s.clients, peer)

	wasAuthed := c.authed
	var uid int64
	if c.user != nil {
		uid = c.user.ID
	}
	if s.byUser[uid] == c {
		delete(s.byUser, uid)
	}
	oldVoice := c.voiceCh
	c.voiceCh = 0
	c.closed = true
	c.authed = false
	close(c.done)
	s.leaveVoiceLocked(uid, oldVoice)
	s.mu.Unlock()

	if c.helloTimer != nil {
		c.helloTimer.Stop()
	}

	if !wasAuthed {
		log.Printf("peer %d disconnected before auth", peer)
		return
	}

	if oldVoice != 0 {
		if ch, err := s.store.ChannelByID(oldVoice); err == nil {
			s.broadcastVoiceState(ch)
		}
	}
	s.broadcastPresence(uid, "offline", 0)
	log.Printf("user %d disconnected (peer %d)", uid, peer)
}

func (s *Server) kick(peer weftnet.PeerID) {
	_ = s.ep.Disconnect(peer)
}

func (s *Server) onData(ev weftnet.Event) {
	s.mu.Lock()
	c := s.clients[ev.Peer]
	if c == nil {
		c = s.pending[ev.Peer]
	}
	s.mu.Unlock()
	if c == nil {
		return
	}

	if ev.Channel == channelVoice {
		s.onVoiceFrame(c, ev.Data)
		return
	}

	var f inFrame
	if err := json.Unmarshal(ev.Data, &f); err != nil {
		c.fail("bad_json", "malformed frame")
		return
	}

	if !c.authed {
		if f.T == "hello" {
			s.authenticate(c, &f)
		} else {
			c.fail("auth_required", "send hello first")
		}
		return
	}

	switch f.T {
	case "ping":
		c.sendJSON(channelControl, &outFrame{T: "pong"})
	case "send":
		s.handleSend(c, &f)
	case "history":
		s.handleHistory(c, &f)
	case "typing":
		s.handleTyping(c, &f)
	case "join_voice":
		s.handleJoinVoice(c, &f)
	case "leave_voice":
		s.handleLeaveVoice(c)
	case "create_guild":
		s.handleCreateGuild(c, &f)
	case "create_channel":
		s.handleCreateChannel(c, &f)
	case "dm_open":
		s.handleDMOpen(c, &f)
	default:
		// Unknown types are ignored for forward compatibility.
	}
}

// ---------------------------------------------------------------------------
// Authentication
// ---------------------------------------------------------------------------

func (s *Server) authenticate(c *Client, f *inFrame) {
	if f.V != 0 && f.V != protocolVersion {
		c.fail("unsupported_version", "this server speaks protocol v1")
		return
	}
	if len(f.ClientNonce) != 64 {
		c.fail("bad_request", "client_nonce must be 32 bytes of hex")
		return
	}

	var (
		user *userRow
		err  error
	)
	switch f.Mode {
	case "register":
		if !usernameRE.MatchString(f.Username) {
			c.fail("bad_username", "username must be 2-32 characters of letters, digits, _ . -")
			return
		}
		if len(f.Password) < 8 {
			c.fail("bad_password", "password must be at least 8 characters")
			return
		}
		hash, err := hashPassword(f.Password)
		if err != nil {
			c.fail("internal", "could not hash password")
			return
		}
		id, err := s.store.CreateUser(f.Username, hash)
		if errors.Is(err, errUsernameTaken) {
			c.fail("username_taken", "that username is taken")
			return
		} else if err != nil {
			log.Printf("create user: %v", err)
			c.fail("internal", "could not create account")
			return
		}
		user = &userRow{ID: id, Username: f.Username}
	case "login":
		user, err = s.store.UserByName(f.Username)
		if errors.Is(err, errNotFound) || (err == nil && !verifyPassword(user.PassHash, f.Password)) {
			// Same message for unknown user and wrong password: do not leak
			// which usernames exist.
			c.fail("bad_password", "invalid username or password")
			return
		} else if err != nil {
			log.Printf("login: %v", err)
			c.fail("internal", "login failed")
			return
		}
	case "resume":
		uid, err := s.store.UserBySession(tokenHash(f.Token))
		if err != nil {
			c.fail("bad_password", "session expired; sign in again")
			return
		}
		user, err = s.store.UserByID(uid)
		if err != nil {
			c.fail("bad_password", "session expired; sign in again")
			return
		}
	default:
		c.fail("bad_request", "mode must be login, register or resume")
		return
	}

	if err := s.store.EnsureDefaultGuild(user.ID); err != nil {
		log.Printf("default guild: %v", err)
	}

	token, th, err := newToken()
	if err != nil {
		c.fail("internal", "could not create session")
		return
	}
	if err := s.store.CreateSession(th, user.ID, sessionTTL); err != nil {
		log.Printf("session: %v", err)
		c.fail("internal", "could not create session")
		return
	}

	serverNonce := randomHex(32)
	sig := s.ident.SignHello(f.ClientNonce, serverNonce, user.Username)

	guilds, err := s.store.GuildsForUser(user.ID)
	if err != nil {
		log.Printf("guilds: %v", err)
		c.fail("internal", "could not load guilds")
		return
	}
	dms, err := s.store.DMChannelsForUser(user.ID)
	if err != nil {
		log.Printf("dms: %v", err)
		c.fail("internal", "could not load DMs")
		return
	}

	// A second login replaces the first: same account, one live client.
	s.mu.Lock()
	var displaced *Client
	if old := s.byUser[user.ID]; old != nil && old != c {
		displaced = old
	}
	delete(s.pending, c.peer)
	s.clients[c.peer] = c
	s.byUser[user.ID] = c
	c.user = user
	c.authed = true
	s.mu.Unlock()
	if displaced != nil {
		displaced.fail("replaced", "signed in from another location")
	}

	c.sendJSON(channelControl, &outFrame{
		T:     "hello_ok",
		V:     protocolVersion,
		User:  &userJSON{ID: user.ID, Username: user.Username, DisplayName: user.Username},
		Token: token,
		Server: &serverJSON{
			Name:        s.cfg.Name,
			PubKey:      s.ident.PubKeyHex(),
			ServerNonce: serverNonce,
			Signature:   sig,
			Fingerprint: s.ident.Fingerprint(),
		},
		Guilds:     guilds,
		DMChannels: dms,
	})
	c.sendJSON(channelPresence, &outFrame{T: "presence_snapshot", Users: s.presenceSnapshot()})
	s.broadcastPresence(user.ID, "online", 0)
	log.Printf("user %d (%s) authenticated from peer %d", user.ID, user.Username, c.peer)
}

// ---------------------------------------------------------------------------
// Text
// ---------------------------------------------------------------------------

func (s *Server) handleSend(c *Client, f *inFrame) {
	body := strings.TrimRight(f.Body, "\n")
	if body == "" {
		c.sendJSON(channelControl, &outFrame{T: "error", Code: "bad_request", Message: "empty message"})
		return
	}
	if len(body) > maxBodyBytes {
		c.sendJSON(channelControl, &outFrame{T: "error", Code: "bad_request", Message: "message too long"})
		return
	}
	ch, err := s.store.ChannelByID(f.ChannelID)
	if err != nil {
		c.sendJSON(channelControl, &outFrame{T: "error", Code: "bad_channel", Message: "unknown channel"})
		return
	}
	if !s.store.CanSee(ch, c.user.ID) {
		c.sendJSON(channelControl, &outFrame{T: "error", Code: "not_member", Message: "not a member of that channel"})
		return
	}
	if !c.chatBucket.allow(1) {
		c.sendJSON(channelControl, &outFrame{T: "error", Code: "rate_limited", Message: "slow down a little"})
		return
	}

	ts := time.Now().UnixMilli()
	id, err := s.store.InsertMessage(ch.ID, c.user.ID, body, ts)
	if err != nil {
		log.Printf("insert message: %v", err)
		c.sendJSON(channelControl, &outFrame{T: "error", Code: "internal", Message: "could not save message"})
		return
	}

	msg := messageJSON{
		ID: id, Nonce: f.Nonce, ChannelID: ch.ID, GuildID: ch.GuildID,
		From: &userJSON{ID: c.user.ID, Username: c.user.Username},
		Body: body, TS: ts,
	}
	out := &outFrame{T: "msg", ID: msg.ID, Nonce: msg.Nonce, ChannelID: msg.ChannelID,
		GuildID: msg.GuildID, From: msg.From, Body: msg.Body, TS: msg.TS}

	for _, other := range s.recipientsFor(ch, 0) {
		other.sendJSON(channelChat, out)
	}
}

func (s *Server) handleHistory(c *Client, f *inFrame) {
	ch, err := s.store.ChannelByID(f.ChannelID)
	if err != nil || !s.store.CanSee(ch, c.user.ID) {
		c.sendJSON(channelControl, &outFrame{T: "error", Code: "not_member", Message: "cannot read that channel"})
		return
	}
	limit := f.Limit
	if limit <= 0 {
		limit = 50
	}
	if limit > 100 {
		limit = 100
	}
	msgs, err := s.store.History(ch.ID, f.Before, limit)
	if err != nil {
		log.Printf("history: %v", err)
		c.sendJSON(channelControl, &outFrame{T: "error", Code: "internal", Message: "could not load history"})
		return
	}
	c.sendJSON(channelChat, &outFrame{T: "history", ChannelID: ch.ID, Messages: msgs})
}

func (s *Server) handleTyping(c *Client, f *inFrame) {
	ch, err := s.store.ChannelByID(f.ChannelID)
	if err != nil || !s.store.CanSee(ch, c.user.ID) {
		return
	}
	now := time.Now()
	s.mu.Lock()
	if now.Sub(c.lastTyping) < 3*time.Second {
		s.mu.Unlock()
		return
	}
	c.lastTyping = now
	s.mu.Unlock()

	out := &outFrame{T: "typing", ChannelID: ch.ID, UserID: c.user.ID, Username: c.user.Username}
	for _, other := range s.recipientsFor(ch, c.user.ID) {
		other.sendJSON(channelPresence, out)
	}
}

// recipientsFor returns the online clients that can see ch, excluding one
// user id (0 = exclude nobody).
//
// The membership query runs before s.mu is taken. The store has a single
// pooled connection, so a database call made while holding s.mu can block
// every other relay goroutine behind it; keeping DB and mutex work strictly
// ordered (DB first, then s.mu) makes that impossible.
func (s *Server) recipientsFor(ch *channelRow, excludeUser int64) []*Client {
	var (
		members []int64
		err     error
	)
	if ch.GuildID != 0 {
		members, err = s.store.GuildMemberIDs(ch.GuildID)
	} else {
		members, err = s.store.DMMemberIDs(ch.ID)
	}
	if err != nil {
		return nil
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]*Client, 0, len(members))
	for _, uid := range members {
		if uid == excludeUser {
			continue
		}
		if c := s.byUser[uid]; c != nil {
			out = append(out, c)
		}
	}
	return out
}

// ---------------------------------------------------------------------------
// Guilds and channels
// ---------------------------------------------------------------------------

func (s *Server) handleCreateGuild(c *Client, f *inFrame) {
	name := strings.TrimSpace(f.Name)
	if len(name) < 2 || len(name) > 48 {
		c.sendJSON(channelControl, &outFrame{T: "error", Code: "bad_request", Message: "guild name must be 2-48 characters"})
		return
	}
	g, err := s.store.CreateGuild(name, c.user.ID)
	if err != nil {
		log.Printf("create guild: %v", err)
		c.sendJSON(channelControl, &outFrame{T: "error", Code: "internal", Message: "could not create guild"})
		return
	}
	c.sendJSON(channelControl, &outFrame{T: "guild_created", GuildID: g.ID, Guild: g})
}

func (s *Server) handleCreateChannel(c *Client, f *inFrame) {
	if !s.store.IsGuildMember(f.GuildID, c.user.ID) {
		c.sendJSON(channelControl, &outFrame{T: "error", Code: "not_member", Message: "not a member of that guild"})
		return
	}
	kind := f.Kind
	if kind != "text" && kind != "voice" {
		c.sendJSON(channelControl, &outFrame{T: "error", Code: "bad_request", Message: "kind must be text or voice"})
		return
	}
	name := sanitizeChannelName(f.Name)
	if name == "" {
		c.sendJSON(channelControl, &outFrame{T: "error", Code: "bad_request", Message: "invalid channel name"})
		return
	}
	ch, err := s.store.CreateChannel(f.GuildID, name, kind)
	if err != nil {
		log.Printf("create channel: %v", err)
		c.sendJSON(channelControl, &outFrame{T: "error", Code: "internal", Message: "could not create channel"})
		return
	}
	out := &outFrame{T: "channel_created", GuildID: f.GuildID, Channel: ch}
	for _, member := range s.recipientsFor(&channelRow{GuildID: f.GuildID}, 0) {
		member.sendJSON(channelControl, out)
	}
}

func sanitizeChannelName(name string) string {
	name = strings.ToLower(strings.TrimSpace(name))
	name = strings.ReplaceAll(name, " ", "-")
	var b strings.Builder
	for _, r := range name {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			b.WriteRune(r)
		}
	}
	out := strings.Trim(b.String(), "-")
	if len(out) > 32 {
		out = out[:32]
	}
	return out
}

func (s *Server) handleDMOpen(c *Client, f *inFrame) {
	peer, err := s.store.UserByName(f.Username)
	if errors.Is(err, errNotFound) {
		c.sendJSON(channelControl, &outFrame{T: "error", Code: "bad_request", Message: "no such user"})
		return
	} else if err != nil {
		c.sendJSON(channelControl, &outFrame{T: "error", Code: "internal", Message: "lookup failed"})
		return
	}
	if peer.ID == c.user.ID {
		c.sendJSON(channelControl, &outFrame{T: "error", Code: "bad_request", Message: "you cannot DM yourself"})
		return
	}
	ch, _, err := s.store.OpenDM(c.user.ID, peer.ID)
	if err != nil {
		log.Printf("open dm: %v", err)
		c.sendJSON(channelControl, &outFrame{T: "error", Code: "internal", Message: "could not open DM"})
		return
	}
	c.sendJSON(channelControl, &outFrame{T: "dm_opened", Channel: ch})

	// Tell the other side so the conversation appears in their sidebar.
	s.mu.Lock()
	other := s.byUser[peer.ID]
	s.mu.Unlock()
	if other != nil {
		mine := &channelJSON{ID: ch.ID, Name: c.user.Username, Kind: "dm",
			Peer: &userJSON{ID: c.user.ID, Username: c.user.Username}}
		other.sendJSON(channelControl, &outFrame{T: "dm_opened", Channel: mine})
	}
}

// ---------------------------------------------------------------------------
// Voice
// ---------------------------------------------------------------------------

func (s *Server) handleJoinVoice(c *Client, f *inFrame) {
	ch, err := s.store.ChannelByID(f.ChannelID)
	if err != nil || ch.Kind != "voice" {
		c.sendJSON(channelControl, &outFrame{T: "error", Code: "bad_channel", Message: "not a voice channel"})
		return
	}
	if !s.store.CanSee(ch, c.user.ID) {
		c.sendJSON(channelControl, &outFrame{T: "error", Code: "not_member", Message: "not a member of that guild"})
		return
	}

	s.mu.Lock()
	if c.voiceCh != 0 && c.voiceCh != ch.ID {
		s.leaveVoiceLocked(c.user.ID, c.voiceCh)
	}
	c.voiceCh = ch.ID
	s.inVoice[c.user.ID] = ch.ID
	if s.voice[ch.ID] == nil {
		s.voice[ch.ID] = make(map[int64]struct{})
	}
	s.voice[ch.ID][c.user.ID] = struct{}{}
	s.mu.Unlock()

	s.broadcastVoiceState(ch)
	s.broadcastPresence(c.user.ID, "online", ch.ID)
}

func (s *Server) handleLeaveVoice(c *Client) {
	s.mu.Lock()
	old := c.voiceCh
	if old == 0 {
		s.mu.Unlock()
		return
	}
	c.voiceCh = 0
	s.leaveVoiceLocked(c.user.ID, old)
	s.mu.Unlock()

	if ch, err := s.store.ChannelByID(old); err == nil {
		s.broadcastVoiceState(ch)
	}
	s.broadcastPresence(c.user.ID, "online", 0)
}

// leaveVoiceLocked removes a user from a voice channel. Caller holds s.mu.
func (s *Server) leaveVoiceLocked(uid, channelID int64) {
	if set := s.voice[channelID]; set != nil {
		delete(set, uid)
		if len(set) == 0 {
			delete(s.voice, channelID)
		}
	}
	if s.inVoice[uid] == channelID {
		delete(s.inVoice, uid)
	}
}

func (s *Server) broadcastVoiceState(ch *channelRow) {
	type member struct {
		UserID   int64  `json:"user_id"`
		Username string `json:"username"`
		Muted    bool   `json:"muted"`
	}
	// Membership comes from the database; everything else comes from the
	// in-memory maps. Query first so no DB call happens under s.mu.
	var guildMembers []int64
	if ch.GuildID != 0 {
		guildMembers, _ = s.store.GuildMemberIDs(ch.GuildID)
	}

	s.mu.Lock()
	set := s.voice[ch.ID]
	members := make([]member, 0, len(set))
	for uid := range set {
		// Everyone in voice is necessarily connected, so byUser is the
		// authoritative and allocation-free source for their name.
		if c := s.byUser[uid]; c != nil && c.user != nil {
			members = append(members, member{UserID: uid, Username: c.user.Username})
		}
	}
	var recipients []*Client
	for _, uid := range guildMembers {
		if c := s.byUser[uid]; c != nil {
			recipients = append(recipients, c)
		}
	}
	s.mu.Unlock()

	// voice_state is not part of outFrame's normal shape (it has a nested
	// member list), so marshal it directly.
	type voiceState struct {
		T       string   `json:"t"`
		Channel *int64   `json:"channel_id"`
		Members []member `json:"members"`
	}
	vs := voiceState{T: "voice_state", Members: members}
	if ch.ID != 0 {
		id := ch.ID
		vs.Channel = &id
	} else {
		vs.Members = []member{}
	}
	data, _ := json.Marshal(vs)
	for _, c := range recipients {
		c.enqueue(outbound{channel: channelControl, delivery: weftnet.ReliableOrdered, data: data})
	}
}

func (s *Server) onVoiceFrame(c *Client, data []byte) {
	if len(data) < 10 || data[0] != 1 {
		return
	}
	kind := data[1]
	if kind != 0 && kind != 1 {
		return
	}
	if kind == 0 && len(data) > 10+maxVoicePayload {
		return
	}
	if !c.voiceBucket.allow(1) {
		return
	}

	s.mu.Lock()
	chID := c.voiceCh
	var targets []weftnet.PeerID
	if chID != 0 {
		for uid := range s.voice[chID] {
			if uid == c.user.ID {
				continue
			}
			if other := s.byUser[uid]; other != nil {
				targets = append(targets, other.peer)
			}
		}
	}
	s.mu.Unlock()

	// Unreliable on purpose: a late audio frame is worthless, and weft-net's
	// UNRELIABLE path never retransmits it.
	for _, peer := range targets {
		_ = s.ep.Send(peer, channelVoice, weftnet.Unreliable, data)
	}
}

// ---------------------------------------------------------------------------
// Presence
// ---------------------------------------------------------------------------

func (s *Server) presenceSnapshot() []presenceJSON {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]presenceJSON, 0, len(s.byUser))
	for uid, c := range s.byUser {
		if c.user == nil {
			continue
		}
		p := presenceJSON{ID: uid, Username: c.user.Username, Status: "online"}
		if ch := s.inVoice[uid]; ch != 0 {
			id := ch
			p.VoiceChannel = &id
		}
		out = append(out, p)
	}
	return out
}

func (s *Server) broadcastPresence(uid int64, status string, voiceCh int64) {
	// Resolve the username before taking s.mu (see recipientsFor).
	u, err := s.store.UserByID(uid)
	if err != nil {
		return
	}
	s.mu.Lock()
	targets := make([]*Client, 0, len(s.byUser))
	for _, c := range s.byUser {
		targets = append(targets, c)
	}
	s.mu.Unlock()
	out := &outFrame{T: "presence", UserID: u.ID, Username: u.Username, Status: status}
	if voiceCh != 0 {
		id := voiceCh
		out.VoiceChannel = &id
	} else {
		out.VoiceChannel = nil
	}
	for _, c := range targets {
		c.sendJSON(channelPresence, out)
	}
}

func (s *Server) Stats() (users int, peers uint32) {
	s.mu.Lock()
	users = len(s.byUser)
	s.mu.Unlock()
	return users, s.ep.PeerCount()
}
