package main

import (
	"database/sql"
	"errors"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

// Store is the persistent half of the server: users, sessions, guilds,
// channels, memberships and message history. Voice and presence are
// in-memory only (they are meaningless after a restart).

type Store struct {
	db *sql.DB
}

type channelRow struct {
	ID      int64
	GuildID int64 // 0 for DM channels
	Name    string
	Kind    string
}

func OpenStore(path string) (*Store, error) {
	db, err := sql.Open("sqlite", path+"?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1) // SQLite writes serialize anyway; avoids lock churn
	s := &Store{db: db}
	if err := s.migrate(); err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}

func (s *Store) Close() error { return s.db.Close() }

func (s *Store) migrate() error {
	schema := `
CREATE TABLE IF NOT EXISTS users (
  id           INTEGER PRIMARY KEY AUTOINCREMENT,
  username     TEXT NOT NULL UNIQUE COLLATE NOCASE,
  display_name TEXT NOT NULL,
  pass_hash    TEXT NOT NULL,
  created_at   INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS sessions (
  token_hash TEXT PRIMARY KEY,
  user_id    INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  created_at INTEGER NOT NULL,
  expires_at INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS guilds (
  id         INTEGER PRIMARY KEY AUTOINCREMENT,
  name       TEXT NOT NULL,
  created_at INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS guild_members (
  guild_id INTEGER NOT NULL REFERENCES guilds(id) ON DELETE CASCADE,
  user_id  INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  PRIMARY KEY (guild_id, user_id)
);
CREATE TABLE IF NOT EXISTS channels (
  id         INTEGER PRIMARY KEY AUTOINCREMENT,
  guild_id   INTEGER REFERENCES guilds(id) ON DELETE CASCADE,
  name       TEXT NOT NULL,
  kind       TEXT NOT NULL,
  created_at INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS dm_members (
  channel_id INTEGER NOT NULL REFERENCES channels(id) ON DELETE CASCADE,
  user_id    INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  PRIMARY KEY (channel_id, user_id)
);
CREATE TABLE IF NOT EXISTS messages (
  id         INTEGER PRIMARY KEY AUTOINCREMENT,
  channel_id INTEGER NOT NULL REFERENCES channels(id) ON DELETE CASCADE,
  user_id    INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  body       TEXT NOT NULL,
  ts         INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_messages_channel ON messages(channel_id, id DESC);
CREATE INDEX IF NOT EXISTS idx_sessions_user ON sessions(user_id);
`
	_, err := s.db.Exec(schema)
	return err
}

var errNotFound = errors.New("not found")

func (s *Store) CreateUser(username, passHash string) (int64, error) {
	now := time.Now().UnixMilli()
	res, err := s.db.Exec(`INSERT INTO users(username, display_name, pass_hash, created_at) VALUES(?,?,?,?)`,
		username, username, passHash, now)
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			return 0, errUsernameTaken
		}
		return 0, err
	}
	return res.LastInsertId()
}

type userRow struct {
	ID       int64
	Username string
	PassHash string
}

func (s *Store) UserByName(username string) (*userRow, error) {
	u := &userRow{}
	err := s.db.QueryRow(`SELECT id, username, pass_hash FROM users WHERE username = ?`, username).
		Scan(&u.ID, &u.Username, &u.PassHash)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, errNotFound
	}
	if err != nil {
		return nil, err
	}
	return u, nil
}

func (s *Store) UserByID(id int64) (*userRow, error) {
	u := &userRow{}
	err := s.db.QueryRow(`SELECT id, username, pass_hash FROM users WHERE id = ?`, id).
		Scan(&u.ID, &u.Username, &u.PassHash)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, errNotFound
	}
	return u, err
}

func (s *Store) CreateSession(tokenHash string, userID int64, ttl time.Duration) error {
	now := time.Now()
	_, err := s.db.Exec(`INSERT INTO sessions(token_hash, user_id, created_at, expires_at) VALUES(?,?,?,?)`,
		tokenHash, userID, now.UnixMilli(), now.Add(ttl).UnixMilli())
	return err
}

func (s *Store) UserBySession(tokenHash string) (int64, error) {
	var userID int64
	err := s.db.QueryRow(`SELECT user_id FROM sessions WHERE token_hash = ? AND expires_at > ?`,
		tokenHash, time.Now().UnixMilli()).Scan(&userID)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, errNotFound
	}
	return userID, err
}

func (s *Store) DeleteSession(tokenHash string) {
	_, _ = s.db.Exec(`DELETE FROM sessions WHERE token_hash = ?`, tokenHash)
}

// EnsureDefaultGuild gives a brand-new user somewhere to talk. The guild is
// shared: the first user creates it, later users are added to it.
func (s *Store) EnsureDefaultGuild(userID int64) error {
	var guildID int64
	err := s.db.QueryRow(`SELECT id FROM guilds WHERE name = ? ORDER BY id LIMIT 1`, "Home").Scan(&guildID)
	if errors.Is(err, sql.ErrNoRows) {
		res, err := s.db.Exec(`INSERT INTO guilds(name, created_at) VALUES(?,?)`, "Home", time.Now().UnixMilli())
		if err != nil {
			return err
		}
		guildID, _ = res.LastInsertId()
		for _, ch := range []struct{ name, kind string }{
			{"general", "text"}, {"random", "text"}, {"Lounge", "voice"},
		} {
			if _, err := s.CreateChannel(guildID, ch.name, ch.kind); err != nil {
				return err
			}
		}
	} else if err != nil {
		return err
	}
	_, err = s.db.Exec(`INSERT OR IGNORE INTO guild_members(guild_id, user_id) VALUES(?,?)`, guildID, userID)
	return err
}

func (s *Store) GuildsForUser(userID int64) ([]guildJSON, error) {
	rows, err := s.db.Query(`
		SELECT g.id, g.name FROM guilds g
		JOIN guild_members m ON m.guild_id = g.id
		WHERE m.user_id = ? ORDER BY g.id`, userID)
	if err != nil {
		return nil, err
	}
	// Collect the guild rows before issuing per-guild queries: with a
	// single pooled connection, querying while this result set is open
	// would wait for a connection that cannot be released.
	type row struct {
		id   int64
		name string
	}
	var list []row
	for rows.Next() {
		var r row
		if err := rows.Scan(&r.id, &r.name); err != nil {
			rows.Close()
			return nil, err
		}
		list = append(list, r)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()

	out := make([]guildJSON, 0, len(list))
	for _, r := range list {
		chans, err := s.ChannelsForGuild(r.id)
		if err != nil {
			return nil, err
		}
		out = append(out, guildJSON{ID: r.id, Name: r.name, Channels: chans})
	}
	return out, nil
}

func (s *Store) ChannelsForGuild(guildID int64) ([]channelJSON, error) {
	rows, err := s.db.Query(`SELECT id, name, kind FROM channels WHERE guild_id = ? ORDER BY id`, guildID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []channelJSON
	for rows.Next() {
		var c channelJSON
		if err := rows.Scan(&c.ID, &c.Name, &c.Kind); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (s *Store) ChannelByID(id int64) (*channelRow, error) {
	c := &channelRow{}
	var guild sql.NullInt64
	err := s.db.QueryRow(`SELECT id, guild_id, name, kind FROM channels WHERE id = ?`, id).
		Scan(&c.ID, &guild, &c.Name, &c.Kind)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, errNotFound
	}
	if err != nil {
		return nil, err
	}
	if guild.Valid {
		c.GuildID = guild.Int64
	}
	return c, nil
}

func (s *Store) IsGuildMember(guildID, userID int64) bool {
	var n int
	_ = s.db.QueryRow(`SELECT COUNT(1) FROM guild_members WHERE guild_id = ? AND user_id = ?`, guildID, userID).Scan(&n)
	return n > 0
}

func (s *Store) IsDMMember(channelID, userID int64) bool {
	var n int
	_ = s.db.QueryRow(`SELECT COUNT(1) FROM dm_members WHERE channel_id = ? AND user_id = ?`, channelID, userID).Scan(&n)
	return n > 0
}

// CanSee reports whether userID may read/write channel ch.
func (s *Store) CanSee(ch *channelRow, userID int64) bool {
	if ch.GuildID != 0 {
		return s.IsGuildMember(ch.GuildID, userID)
	}
	return s.IsDMMember(ch.ID, userID)
}

func (s *Store) InsertMessage(channelID, userID int64, body string, ts int64) (int64, error) {
	res, err := s.db.Exec(`INSERT INTO messages(channel_id, user_id, body, ts) VALUES(?,?,?,?)`,
		channelID, userID, body, ts)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

func (s *Store) History(channelID, before int64, limit int) ([]messageJSON, error) {
	q := `SELECT m.id, m.user_id, u.username, m.body, m.ts, COALESCE(c.guild_id,0)
	      FROM messages m
	      JOIN users u ON u.id = m.user_id
	      JOIN channels c ON c.id = m.channel_id
	      WHERE m.channel_id = ?`
	args := []any{channelID}
	if before > 0 {
		q += ` AND m.id < ?`
		args = append(args, before)
	}
	q += ` ORDER BY m.id DESC LIMIT ?`
	args = append(args, limit)

	rows, err := s.db.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var desc []messageJSON
	for rows.Next() {
		var m messageJSON
		var uid int64
		var uname string
		if err := rows.Scan(&m.ID, &uid, &uname, &m.Body, &m.TS, &m.GuildID); err != nil {
			return nil, err
		}
		m.ChannelID = channelID
		m.From = &userJSON{ID: uid, Username: uname}
		desc = append(desc, m)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	// Callers (and the UI) want ascending order within the page.
	for i, j := 0, len(desc)-1; i < j; i, j = i+1, j-1 {
		desc[i], desc[j] = desc[j], desc[i]
	}
	return desc, nil
}

func (s *Store) CreateGuild(name string, userID int64) (*guildJSON, error) {
	res, err := s.db.Exec(`INSERT INTO guilds(name, created_at) VALUES(?,?)`, name, time.Now().UnixMilli())
	if err != nil {
		return nil, err
	}
	gid, _ := res.LastInsertId()
	if _, err := s.db.Exec(`INSERT INTO guild_members(guild_id, user_id) VALUES(?,?)`, gid, userID); err != nil {
		return nil, err
	}
	for _, ch := range []struct{ name, kind string }{{"general", "text"}, {"Lounge", "voice"}} {
		if _, err := s.CreateChannel(gid, ch.name, ch.kind); err != nil {
			return nil, err
		}
	}
	chans, err := s.ChannelsForGuild(gid)
	if err != nil {
		return nil, err
	}
	return &guildJSON{ID: gid, Name: name, Channels: chans}, nil
}

func (s *Store) CreateChannel(guildID int64, name, kind string) (*channelJSON, error) {
	res, err := s.db.Exec(`INSERT INTO channels(guild_id, name, kind, created_at) VALUES(?,?,?,?)`,
		guildID, name, kind, time.Now().UnixMilli())
	if err != nil {
		return nil, err
	}
	id, _ := res.LastInsertId()
	return &channelJSON{ID: id, Name: name, Kind: kind}, nil
}

func (s *Store) GuildMemberIDs(guildID int64) ([]int64, error) {
	rows, err := s.db.Query(`SELECT user_id FROM guild_members WHERE guild_id = ?`, guildID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// OpenDM returns the existing 1:1 channel between a and b, or creates one.
func (s *Store) OpenDM(a, b int64) (*channelJSON, *userRow, error) {
	var chID int64
	err := s.db.QueryRow(`
		SELECT c.id FROM channels c
		JOIN dm_members m1 ON m1.channel_id = c.id AND m1.user_id = ?
		JOIN dm_members m2 ON m2.channel_id = c.id AND m2.user_id = ?
		WHERE c.kind = 'dm' LIMIT 1`, a, b).Scan(&chID)

	peer, err2 := s.UserByID(b)
	if err2 != nil {
		return nil, nil, err2
	}

	if errors.Is(err, sql.ErrNoRows) {
		res, err := s.db.Exec(`INSERT INTO channels(guild_id, name, kind, created_at) VALUES(NULL,?,?,?)`,
			peer.Username, "dm", time.Now().UnixMilli())
		if err != nil {
			return nil, nil, err
		}
		chID, _ = res.LastInsertId()
		for _, uid := range []int64{a, b} {
			if _, err := s.db.Exec(`INSERT INTO dm_members(channel_id, user_id) VALUES(?,?)`, chID, uid); err != nil {
				return nil, nil, err
			}
		}
	} else if err != nil {
		return nil, nil, err
	}
	return &channelJSON{ID: chID, Name: peer.Username, Kind: "dm",
		Peer: &userJSON{ID: peer.ID, Username: peer.Username}}, peer, nil
}

func (s *Store) DMChannelsForUser(userID int64) ([]channelJSON, error) {
	rows, err := s.db.Query(`
		SELECT c.id, u.id, u.username
		FROM channels c
		JOIN dm_members mine ON mine.channel_id = c.id AND mine.user_id = ?
		JOIN dm_members other ON other.channel_id = c.id AND other.user_id != ?
		JOIN users u ON u.id = other.user_id
		WHERE c.kind = 'dm'
		ORDER BY c.id`, userID, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []channelJSON
	for rows.Next() {
		var c channelJSON
		var peer userJSON
		if err := rows.Scan(&c.ID, &peer.ID, &peer.Username); err != nil {
			return nil, err
		}
		c.Name = peer.Username
		c.Kind = "dm"
		c.Peer = &peer
		out = append(out, c)
	}
	return out, rows.Err()
}

// DMMemberIDs lists the participants of a DM channel. Callers use it to map
// members to online clients without touching the database under a lock.
func (s *Store) DMMemberIDs(channelID int64) ([]int64, error) {
	rows, err := s.db.Query(`SELECT user_id FROM dm_members WHERE channel_id = ?`, channelID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

func (s *Store) UserCount() (int, error) {
	var n int
	err := s.db.QueryRow(`SELECT COUNT(1) FROM users`).Scan(&n)
	return n, err
}

func (s *Store) PurgeExpiredSessions() {
	_, _ = s.db.Exec(`DELETE FROM sessions WHERE expires_at <= ?`, time.Now().UnixMilli())
}
