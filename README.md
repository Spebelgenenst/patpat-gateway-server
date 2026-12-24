# PatPat Gateway Server

The server for [patpat-gateway](https://github.com/Spebelgenenst/patpat-gateway), a fork of the
[PatPat](https://github.com/LopyMine/PatPat) Minecraft mod. It lets you and your friends see each other's pats on
servers which don't have the PatPat plugin, for example on Hypixel.

It is **not** a Minecraft server. You host it somewhere, and the mod of every friend connects to it while they play:

```
 your Minecraft  ──────────►  Hypixel  ◄──────────  Minecraft of a friend
       │                                                     │
       └──── pats ────►  PatPat gateway (this)  ──── pats ───┘
```

## Start

It is one small program without dependencies. Get the one for your system from the artifacts of the *Build* workflow on
GitHub (on Linux and macOS, make it executable with `chmod +x`), or build it with `go build` (needs Go 1.24 or newer), and start it:

```bash
./patpat-gateway-server
```

The first start creates `config.json` with a random password and prints the command for your friends:

```
Players connect with: /patpat-client gateway set <your address>:25580 <password>
```

Everybody runs that command once in Minecraft, with the public address of your server. If you host it at home, forward
**TCP port 25580** in your router.

Alternatives:

- **Docker:** `docker compose up -d`, the password is in the output of `docker compose logs`.
- **systemd:** see [deploy/patpat-gateway.service](deploy/patpat-gateway.service).

## Config

`config.json` is in the current directory, or in the directory which you pass as the first argument.

| Option | Default | |
|---|---|---|
| `host`, `port` | `0.0.0.0`, `25580` | Where the gateway listens. |
| `onlineMode` | `true` | Asks Mojang whether players own their account, like a Minecraft server does. Without it, everybody with the password can pretend to be somebody else. |
| `password` | random | Players need it to connect. Empty means no password. |
| `maxPlayers` | `50` | |
| `debug` | `false` | Logs every pat. |
| `listMode` | `DISABLED` | Who can pat: `DISABLED` (everybody), `WHITELIST` (only players in `player-list.txt`) or `BLACKLIST` (everybody else). |
| `rateLimit` | disabled | A player has `tokenLimit` pats and gets `tokenIncrement` back every `tokenInterval` (`1sec`, `5min`, `1hour`, ...). |

`listMode`, `rateLimit` and `player-list.txt` work like in the
[PatPat plugin](https://github.com/LopyMine/PatPat-Plugin).

## Console

Type `help` for all commands. They are the ones of the plugin: `info`, `list`, `ratelimit`, `reload` and `pat`, plus
`kick` and `stop`.

Two things of the plugin don't exist here, because they need a Minecraft server: permissions and the plugin API.
The gateway also can't check whether a player is close enough to the entity which they pat.

## TLS

The password and the access token of your Minecraft account are never sent to the gateway, but the names of players
and their pats aren't encrypted. If you want encryption, put a reverse proxy like Caddy in front:

```
gateway.example.com {
	reverse_proxy 127.0.0.1:25580
}
```

Players use `wss://gateway.example.com` as the address then. This also works with tunnels that support WebSockets, so
you don't have to open a port.

## Resources

Measured on Linux with a load generator that connects and pats like the mod. Everybody pats 5 times per second without
a break, which is the most that the mod allows by default:

| | 1.0.0 (Java) | 2.0.0 (Go) |
|---|---|---|
| Memory without players | 80 MB | 10 MB |
| Memory with 50 players | 182 MB | 16 MB |
| CPU with 5 players | 3.7 % of a core | 0.5 % of a core |
| CPU with 50 players | 14.8 % of a core | 7.1 % of a core |

A client with a connection that is too slow misses pats, others don't have to wait for it.

## Update from 1.0.0

Replace the jar with the new program and keep `config.json` and `player-list.txt`. Players don't have to change anything.

## Development

`go test ./...` runs the tests, `./build.sh` builds the program for all systems. The protocol is described in
[PROTOCOL.md](PROTOCOL.md).

## License

[GPL-3.0](LICENSE). The behavior of the player list, the rate limit and the commands and parts of their code are based
on the [PatPat plugin](https://github.com/LopyMine/PatPat-Plugin) by LopyMine and nikita51, which is licensed under the
[LGPL-3.0](COPYING.LESSER).
The libraries in the program are listed in [THIRD_PARTY_LICENSES](THIRD_PARTY_LICENSES).
