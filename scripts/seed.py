#!/usr/bin/env python3
"""Seed a running weftchat server with a second user, some messages and a
voice presence. Used by bin/screenshot and manual demos.

    python3 scripts/seed.py 127.0.0.1 9300 bob [--stay 20]
"""

import argparse
import json
import sys
import time

from weft_net import Client, EventType

CONTROL, CHAT, PRESENCE, VOICE = 0, 1, 2, 3


def wait_for(client, kind, timeout=5.0):
    deadline = time.time() + timeout
    while time.time() < deadline:
        ev = client.poll(0.2)
        if ev is None or ev.type != EventType.DATA:
            continue
        try:
            frame = json.loads(ev.data)
        except (ValueError, UnicodeDecodeError):
            continue
        if frame.get("t") == kind:
            return frame
    raise TimeoutError(f"no {kind!r} frame within {timeout}s")


def channel_id(guilds, guild_name, channel_name):
    for guild in guilds:
        if guild["name"] != guild_name:
            continue
        for channel in guild["channels"]:
            if channel["name"] == channel_name:
                return channel["id"]
    raise KeyError(f"{guild_name}/{channel_name}")


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("host", nargs="?", default="127.0.0.1")
    ap.add_argument("port", nargs="?", type=int, default=9100)
    ap.add_argument("username", nargs="?", default="bob")
    ap.add_argument("--password", default="weftchat-demo-password")
    ap.add_argument("--stay", type=float, default=20.0)
    args = ap.parse_args()

    client = Client()
    peer = client.connect(args.host, args.port)
    client.wait_connected(5.0)

    client.send(peer, CONTROL, json.dumps({
        "t": "hello", "v": 1, "mode": "register",
        "username": args.username, "password": args.password,
        "client_nonce": "ab" * 32,
    }).encode())
    hello = wait_for(client, "hello_ok")
    general = channel_id(hello["guilds"], "Home", "general")
    lounge = channel_id(hello["guilds"], "Home", "Lounge")

    lines = [
        "hey! the new client is up",
        "text goes over weft-net's reliable ordered channel",
        "voice is a separate unreliable channel, so a lost frame never delays chat",
        "join the Lounge when you're ready to test the mic",
    ]
    for line in lines:
        client.send(peer, CHAT, json.dumps({
            "t": "send", "channel_id": general, "body": line,
        }).encode())
        time.sleep(0.35)

    client.send(peer, CONTROL, json.dumps({
        "t": "join_voice", "channel_id": lounge,
    }).encode())

    # Stay connected so the screenshot shows a live second member.
    time.sleep(args.stay)
    client.close()


if __name__ == "__main__":
    sys.exit(main())
