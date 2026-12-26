# weftchat

![weftchat](docs/screenshot.png)

A Discord-shaped chat and voice app that runs over
[weft-net](https://github.com/printwithbrackets/weft-net): one encrypted UDP
endpoint, no TLS, no accounts on someone else's cloud. You run the relay, you
own the data.

- **Text and voice in one app.** Text goes over weft-net's reliable ordered
  channel; Opus audio uses the unreliable channel, so a lost packet never
  delays chat.
- **Server-first, not peer-to-peer.** Every client talks only to the relay.
  That is what makes voice work with more than two people and through NATs,
  and it keeps IP addresses private.
- **Verified server identity.** weft-net encrypts but does not authenticate.
  On first connect the client pins the server's Ed25519 key per `host:port`
  and warns loudly if it ever changes.
- **Native, keyboard-first, themed.** A Qt 6 / Qt Quick app that follows the
  Omarchy accent colour and Hyprland's corner rounding live.

The wire contract lives in [protocol/PROTOCOL.md](protocol/PROTOCOL.md).

## Layout

```
protocol/PROTOCOL.md   wire protocol v1
server/                Go relay: auth, guilds, history, DMs, voice relay
desktop/               Qt 6 desktop client
desktop/pkgbuild/      PKGBUILD, .desktop entry and icon
scripts/seed.py        demo user/messages/voice presence for screenshots
bin/                   build, test and install for the whole repo
```

## Build

Requirements: Go 1.26+, a C toolchain, `qmake6`, Qt 6 (base, declarative,
quickcontrols2, multimedia, svg), `opus`, `libsodium`, and weft-net built
next to this repo.

```sh
make -C ../weft-net     # once, produces ../weft-net/build/libweft_net.a
bin/build               # server/build/weftchat-server + desktop/build/weftchat
bin/test                # Go integration tests + Qt unit tests, headless
```

If weft-net lives elsewhere, set `WEFT_NET_DIR=/path/to/weft-net`.

## Run a server

```sh
./server/build/weftchat-server \
  -port 9100 \
  -data ~/.local/share/weftchat \
  -health 127.0.0.1:9101
```

The first start prints the server fingerprint. Put it somewhere users can
read it; they compare it against what the client shows on first connect.
Health and account count are at `http://127.0.0.1:9101/healthz`.

On a public host: open the UDP port, point `-bind` at the public interface,
and keep the health port on loopback (or behind your reverse proxy).

## Run the client

```sh
./desktop/build/weftchat
```

The login screen takes `host`, `port`, a username and a password. Registering
creates the account and drops you into **Home**, which starts with `#general`,
`#random` and a `Lounge` voice channel.

Headless options, used by `scripts/seed.py` and the screenshot harness:

```sh
QT_QPA_PLATFORM=offscreen QT_QUICK_BACKEND=software \
  ./desktop/build/weftchat --host 127.0.0.1 --port 9100 \
  --user alice --password 'a long password' --register \
  --screenshot /tmp/chat.png
```

## Install as an app

```sh
bin/install             # makepkg -fsi; adds weftchat to the Omarchy launcher
```

## Shortcuts

| Key | Action |
| --- | --- |
| `Ctrl+K` | Jump to a channel |
| `Ctrl+Shift+M` | Mute or unmute the microphone |
| `Ctrl+Shift+D` | Deafen (also mutes) |
| `Esc` | Leave the current voice channel / close overlays |
| `?` | Show the shortcut overlay |
| `Q` | Quit |

## Design notes

**Authentication.** weft-net gives confidentiality and integrity but not a
verified peer. The server therefore signs a transcript of
`client_nonce | server_nonce | username` with its Ed25519 key; the client
checks the signature and pins the public key on first connect (TOFU). Passwords
are Argon2id (`m=32 MiB, t=2, p=2`), with the parameters stored in the hash so
they can be raised later. Session tokens are random 32-byte values, stored
hashed, and can resume a connection without the password.

**Voice.** The client captures 48 kHz mono, encodes 20 ms Opus frames at
32 kbps VBR with in-band FEC, and prefixes each packet with a ten-byte header
(`version`, `kind`, stream id, sequence). The relay forwards frames without
decoding them and the client mixes the remote streams. Keepalive frames
(`kind = 1`) have no payload.

**Why a single SQLite connection.** The store sets `MaxOpenConns(1)`; SQLite
serialises writes anyway, and one connection avoids lock churn. The cost is
that any database call made while holding the relay mutex can stall every
other goroutine. The rule in `server/hub.go` is therefore: **query first,
then lock**, never the other way round.

## License

MIT. See [LICENSE](LICENSE).
