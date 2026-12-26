# weftchat wire protocol v1

weftchat runs over a single **weft-net** connection between each client and
the relay server. weft-net already provides encryption (X25519 + AES-256-GCM),
reliability/ordering per message, fragmentation up to 256 KB, and its own
handshake. This document is the *application* layer that rides on top.

## Channels

| weft-net channel | name     | delivery                       | payload |
|------------------|----------|--------------------------------|---------|
| 0                | CONTROL  | `RELIABLE_ORDERED`             | JSON    |
| 1                | CHAT     | `RELIABLE_ORDERED`             | JSON    |
| 2                | PRESENCE | `RELIABLE_ORDERED` / `UNRELIABLE_SEQUENCED` (typing) | JSON |
| 3                | VOICE    | `UNRELIABLE`                   | binary  |

A weft-net message is one complete frame: never concatenate JSON objects and
never rely on newline framing.

## Envelope

Every JSON frame is a UTF-8 object with a string field `t` (type). Unknown
types MUST be ignored (forward compatibility). The server closes the
connection on malformed JSON or on a frame larger than 256 KB.

## 1. Authentication and server identity

weft-net's transport handshake is encrypted but does **not** authenticate the
server (ephemeral keys, no long-term identity). weftchat adds that at the
application layer:

1. The client generates a random 32-byte `client_nonce`.
2. It sends `hello` on CONTROL.
3. The server replies `hello_ok` containing its Ed25519 public key, a random
   `server_nonce`, and an Ed25519 `signature`.
4. The client verifies `signature` over

   ```
   "weftchat-hello-v1|" + client_nonce_hex + "|" + server_nonce_hex + "|" + username
   ```

   using the server key it pinned for this `host:port` on first use. A key
   change is a hard error and requires explicit user re-trust.

The signature proves the peer holds the server key. It does not make the UDP
path confidential against an active relay (weft-net is not a full QUIC/DTLS
replacement); DMs will add end-to-end encryption in v2. Treat server pinning
as the trust anchor and keep the server key private.

### hello

```json
{"t":"hello","v":1,"mode":"login","username":"alice","password":"hunter2","client_nonce":"<64 hex chars>"}
```

`mode` is `login`, `register`, or `resume`. For `resume`:

```json
{"t":"hello","v":1,"mode":"resume","token":"<session token>","client_nonce":"<64 hex>"}
```

### hello_ok

```json
{
  "t":"hello_ok","v":1,
  "user":{"id":1,"username":"alice","display_name":"Alice"},
  "token":"<session token>",
  "server":{"name":"weftchat","pubkey":"<64 hex>","server_nonce":"<64 hex>","signature":"<128 hex>","fingerprint":"AB12 CD34 ..."},
  "guilds":[{"id":1,"name":"Home","channels":[
      {"id":1,"name":"general","kind":"text"},
      {"id":2,"name":"random","kind":"text"},
      {"id":3,"name":"Lounge","kind":"voice"}]}],
  "dm_channels":[{"id":9,"name":"bob","kind":"dm","peer":{"id":2,"username":"bob"}}]
}
```

### error

```json
{"t":"error","code":"bad_password","message":"invalid username or password","fatal":true}
```

`fatal: true` means the server will disconnect after sending it. Non-fatal
errors are advisory (e.g. a rate limit on one message).

## 2. Text

### send (client → server)

```json
{"t":"send","nonce":"<client uuid>","channel_id":1,"body":"hello world"}
```

`nonce` is echoed in the resulting `msg` so the sender can reconcile its
optimistic local echo. Bodies are capped at 4000 UTF-8 bytes and 5 messages
per 5 seconds per user (burst 5).

### msg (server → clients)

```json
{"t":"msg","id":42,"nonce":"<echoed or absent>","channel_id":1,"guild_id":1,
 "from":{"id":1,"username":"alice"},"body":"hello world","ts":1763500000000}
```

### history

```json
{"t":"history","channel_id":1,"before":42,"limit":50}
```

`before` is optional (0/absent = newest). `limit` is clamped to 1..100.

```json
{"t":"history","channel_id":1,"messages":[ ...msg objects in ascending id order... ]}
```

## 3. Presence and typing

### presence_snapshot (server → client, after hello_ok)

```json
{"t":"presence_snapshot","users":[
  {"id":1,"username":"alice","status":"online","voice_channel_id":null}
]}
```

### presence (server → clients)

```json
{"t":"presence","user_id":2,"username":"bob","status":"online","voice_channel_id":3}
```

`status` is `online` or `offline`. Sent when a user connects, disconnects,
joins/leaves voice, or mutes.

### typing (client → server, PRESENCE, `UNRELIABLE_SEQUENCED`)

```json
{"t":"typing","channel_id":1}
```

### typing (server → other clients, PRESENCE)

```json
{"t":"typing","channel_id":1,"user_id":1,"username":"alice"}
```

Clients show the indicator for ~5 seconds and rate-limit sending to once per
3 seconds.

## 4. Voice

### join_voice / leave_voice (client → server, CONTROL)

```json
{"t":"join_voice","channel_id":3}
{"t":"leave_voice"}
```

Only channels of kind `voice` may be joined. Joining a second channel leaves
the first.

### voice_state (server → guild members, CONTROL)

```json
{"t":"voice_state","channel_id":3,"members":[
  {"user_id":1,"username":"alice","muted":false}
]}
```

A `voice_state` with `channel_id: null` and an empty member list is sent when
the last member leaves.

### Voice frames (channel 3, binary, `UNRELIABLE`)

```
offset  size  field
0       1     version = 1
1       1     kind: 0 = opus audio, 1 = keepalive
2       4     stream_id (u32 big-endian, the sender's user id)
6       4     sequence  (u32 big-endian, per stream, wraps)
10      n     opus payload (kind 0 only)
```

Audio parameters: **Opus, 48 kHz, mono, 20 ms frames (960 samples),
32 kbps VBR, in-band FEC, DTX off**. A receiver keeps a 3-frame jitter buffer
per stream and mixes all active streams into one output device.

The server relays a frame unchanged to every *other* member of the same voice
channel. It never decodes audio. Limits: 100 frames/second/user, 400-byte
payload, and membership is checked on every frame.

## 5. Guilds and channels

### create_guild

```json
{"t":"create_guild","name":"Friends"}
```

Server creates the guild, adds the caller as a member, and creates `#general`
(text) and `Lounge` (voice). Broadcast: `guild_created` with the same shape
as a guild in `hello_ok`.

### create_channel

```json
{"t":"create_channel","guild_id":1,"name":"memes","kind":"text"}
```

`kind` is `text` or `voice`. Name is lowercased, spaces become `-`, and it is
capped at 32 characters. Broadcast: `channel_created`:

```json
{"t":"channel_created","guild_id":1,"channel":{"id":7,"name":"memes","kind":"text"}}
```

## 6. Direct messages

### dm_open (client → server)

```json
{"t":"dm_open","username":"bob"}
```

Returns the existing 1:1 channel or creates one:

```json
{"t":"dm_opened","channel":{"id":9,"name":"bob","kind":"dm","peer":{"id":2,"username":"bob"}}}
```

DMs use the same `send` / `msg` / `history` path with their `channel_id`.

## 7. Errors and limits

| code                | meaning |
|---------------------|---------|
| `bad_json`          | malformed frame |
| `unsupported_version` | `v` is not 1 |
| `auth_required`     | frame before `hello_ok` |
| `bad_password`      | login failed |
| `username_taken`    | registration failed |
| `bad_username`      | not 2..32 chars of `[a-zA-Z0-9_.-]` |
| `rate_limited`      | too many messages/frames |
| `not_member`        | channel not visible to this user |
| `bad_channel`       | unknown channel or wrong kind |
| `bad_request`       | missing/invalid fields |
| `server_full`       | connection limit reached |

Server-side caps: 4000-byte message body, 100 voice frames/s, 5 chat
messages/5 s (burst 5), 256 KB frame, 512 connections.
