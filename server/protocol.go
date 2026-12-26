package main

// Wire types for protocol v1. Every struct is a JSON object with a "t" type
// discriminator. Fields are kept small and stable; unknown fields are
// ignored by encoding/json on both sides, which is what gives us forward
// compatibility.

const protocolVersion = 1

const (
	channelControl  = 0
	channelChat     = 1
	channelPresence = 2
	channelVoice    = 3
)

// Client -> server frames.

type inFrame struct {
	T string `json:"t"`
	V int    `json:"v,omitempty"`
	// hello
	Mode        string `json:"mode,omitempty"`
	Username    string `json:"username,omitempty"`
	Password    string `json:"password,omitempty"`
	Token       string `json:"token,omitempty"`
	ClientNonce string `json:"client_nonce,omitempty"`
	// send
	Nonce     string `json:"nonce,omitempty"`
	ChannelID int64  `json:"channel_id,omitempty"`
	Body      string `json:"body,omitempty"`
	// history
	Before int64 `json:"before,omitempty"`
	Limit  int   `json:"limit,omitempty"`
	// guilds / channels
	Name    string `json:"name,omitempty"`
	Kind    string `json:"kind,omitempty"`
	GuildID int64  `json:"guild_id,omitempty"`
}

// Server -> client frames. We use one flexible struct rather than a type per
// message; it keeps the encoder allocation-free enough for chat volumes and
// makes adding a field a one-line change.

type outFrame struct {
	T string `json:"t"`

	V int `json:"v,omitempty"`

	// hello_ok
	User       *userJSON     `json:"user,omitempty"`
	Token      string        `json:"token,omitempty"`
	Server     *serverJSON   `json:"server,omitempty"`
	Guilds     []guildJSON   `json:"guilds,omitempty"`
	DMChannels []channelJSON `json:"dm_channels,omitempty"`

	// error
	Code    string `json:"code,omitempty"`
	Message string `json:"message,omitempty"`
	Fatal   bool   `json:"fatal,omitempty"`

	// msg / history
	ID        int64         `json:"id,omitempty"`
	Nonce     string        `json:"nonce,omitempty"`
	ChannelID int64         `json:"channel_id,omitempty"`
	GuildID   int64         `json:"guild_id,omitempty"`
	From      *userJSON     `json:"from,omitempty"`
	Body      string        `json:"body,omitempty"`
	TS        int64         `json:"ts,omitempty"`
	Messages  []messageJSON `json:"messages,omitempty"`

	// presence
	UserID       int64          `json:"user_id,omitempty"`
	Username     string         `json:"username,omitempty"`
	Status       string         `json:"status,omitempty"`
	VoiceChannel *int64         `json:"voice_channel_id"`
	Users        []presenceJSON `json:"users,omitempty"`

	// guild/channel creation
	Channel *channelJSON `json:"channel,omitempty"`
	Guild   *guildJSON   `json:"guild,omitempty"`
}

type userJSON struct {
	ID          int64  `json:"id"`
	Username    string `json:"username"`
	DisplayName string `json:"display_name,omitempty"`
}

type serverJSON struct {
	Name        string `json:"name"`
	PubKey      string `json:"pubkey"`
	ServerNonce string `json:"server_nonce"`
	Signature   string `json:"signature"`
	Fingerprint string `json:"fingerprint"`
}

type guildJSON struct {
	ID       int64         `json:"id"`
	Name     string        `json:"name"`
	Channels []channelJSON `json:"channels"`
}

type channelJSON struct {
	ID   int64     `json:"id"`
	Name string    `json:"name"`
	Kind string    `json:"kind"`
	Peer *userJSON `json:"peer,omitempty"`
}

type messageJSON struct {
	ID        int64     `json:"id"`
	Nonce     string    `json:"nonce,omitempty"`
	ChannelID int64     `json:"channel_id"`
	GuildID   int64     `json:"guild_id,omitempty"`
	From      *userJSON `json:"from"`
	Body      string    `json:"body"`
	TS        int64     `json:"ts"`
}

type presenceJSON struct {
	ID           int64  `json:"id"`
	Username     string `json:"username"`
	Status       string `json:"status"`
	VoiceChannel *int64 `json:"voice_channel_id"`
}
