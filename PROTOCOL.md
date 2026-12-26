# Gateway protocol, version 1

WebSocket with JSON text messages, every message is an object with a `type`. Both sides ignore unknown types and unknown
fields after the login. Messages to the gateway are limited to 4096 bytes.

The gateway sends a ping every 30 seconds.

## Login

```
gateway ► client   {"type": "challenge", "protocol": 1, "nonce": "<32 hex>", "onlineMode": true, "password": true}
client  ► gateway  {"type": "login", "protocol": 1, "mod": "1.3.3", "name": "Alice", "uuid": "...", "nonce": "<32 hex>", "proof": "<hex>"}
gateway ► client   {"type": "welcome", "you": {"uuid": "...", "name": "Alice"}}
```

`proof` is needed if `password` of the challenge is true:

```
hex(HMAC-SHA256(key = password, "<gateway nonce>:<client nonce>:<name>"))
```

If `onlineMode` is true, the client calls `joinServer` of the Mojang session service before it sends the login, and the
gateway calls `hasJoined`. Name and UUID of the answer are used, the ones of the login are ignored. The server id is

```
hex(SHA-1("patpat-gateway:<gateway nonce>:<client nonce>"))
```

The client has to calculate it by itself with its own random nonce. If it accepted a server id from the gateway, a
malicious gateway could use it to join another Minecraft server as this player.

## Messages after the login

**`pat`, client ► gateway:** the player patted an entity. `id` and `selfId` are the network ids of the entity and of the
player themselves.

```json
{"type": "pat", "entity": {"uuid": "...", "id": 42, "type": "minecraft:wolf"}, "selfId": 7}
```

**`pat`, gateway ► client:** sent to everybody except the sender. `who` is missing if the pat comes from the console.

```json
{"type": "pat", "entity": {"uuid": "...", "id": 42, "type": "minecraft:wolf"}, "who": {"uuid": "...", "name": "Alice", "id": 7}}
```

The gateway doesn't know where players are. The receiver looks for an entity with the UUID in its world and ignores the
pat if there is none. The network id is a fallback for servers which show different UUIDs to different players. It is
used only if the player `who` is visible, and the entity with this id has the same type and is close to them.

**`players`, gateway ► client:** everybody who is connected, sent after each change.

```json
{"type": "players", "players": [{"uuid": "...", "name": "Alice"}]}
```

## Close codes

The client reconnects with an increasing delay, except after the codes 4000 - 4099.

| Code | |
|---|---|
| 4000 | Invalid message or unsupported protocol version |
| 4001 | Wrong password |
| 4002 | Mojang didn't confirm the account |
| 4003 | The same player connected from another game |
| 4004 | Kicked |
| 4100 | Gateway is full |
| 4101 | Login took too long |
| 4102 | Mojang session servers are unavailable |
| 4103 | Too many messages |
