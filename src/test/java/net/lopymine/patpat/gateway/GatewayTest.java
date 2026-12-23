package net.lopymine.patpat.gateway;

import static org.junit.jupiter.api.Assertions.*;

import com.google.gson.JsonObject;
import com.sun.net.httpserver.HttpServer;
import java.net.InetSocketAddress;
import java.nio.charset.StandardCharsets;
import java.nio.file.*;
import java.util.*;
import java.util.concurrent.*;
import net.lopymine.patpat.gateway.auth.*;
import net.lopymine.patpat.gateway.command.GatewayCommands;
import net.lopymine.patpat.gateway.config.GatewayConfig;
import net.lopymine.patpat.gateway.net.CloseCode;
import org.junit.jupiter.api.*;
import org.junit.jupiter.api.io.TempDir;

@Timeout(30)
class GatewayTest {

	private static final String PASSWORD = "sécret pass";

	@TempDir
	private Path directory;
	private Gateway gateway;
	private HttpServer mojang;
	private int port;
	private final List<String> output = new CopyOnWriteArrayList<>();
	private GatewayCommands commands;
	/** Server ids which players "joined", by nickname. */
	private final Map<String, String> joined = new ConcurrentHashMap<>();

	private void start(boolean onlineMode) throws Exception {
		this.mojang = HttpServer.create(new InetSocketAddress("127.0.0.1", 0), 0);
		this.mojang.createContext("/session/minecraft/hasJoined", exchange -> {
			String query = exchange.getRequestURI().getQuery();
			String name = query.replaceAll(".*username=([^&]*).*", "$1");
			String serverId = query.replaceAll(".*serverId=([^&]*).*", "$1");
			if (serverId.equals(this.joined.get(name))) {
				byte[] body = "{\"id\":\"11111111222233334444555555555555\",\"name\":\"%s\"}".formatted(name).getBytes(StandardCharsets.UTF_8);
				exchange.sendResponseHeaders(200, body.length);
				exchange.getResponseBody().write(body);
			} else {
				exchange.sendResponseHeaders(204, -1);
			}
			exchange.close();
		});
		this.mojang.start();
		String mojangHost = "http://127.0.0.1:" + this.mojang.getAddress().getPort();

		GatewayConfig config = new GatewayConfig();
		config.host       = "127.0.0.1";
		config.port       = 0;
		config.onlineMode = onlineMode;
		config.password   = PASSWORD;
		config.save(this.directory);

		this.gateway  = new Gateway(this.directory, new MojangApi(mojangHost, mojangHost));
		this.port     = this.gateway.start();
		this.commands = new GatewayCommands(this.gateway, this.output::add);
	}

	@AfterEach
	void stop() throws Exception {
		this.gateway.close();
		this.mojang.stop(0);
	}

	@Test
	void relaysPatsToOthersWithVerifiedSender() throws Exception {
		this.start(false);
		try (TestClient alice = TestClient.loggedIn(this.port, "Alice", PASSWORD);
		     TestClient bob = TestClient.loggedIn(this.port, "Bob", PASSWORD)) {
			UUID wolf = UUID.randomUUID();
			// A client can't pretend to be somebody else, "who" is set by the gateway
			alice.send("""
					{"type":"pat","entity":{"uuid":"%s","id":42,"type":"minecraft:wolf"},"selfId":7,"who":{"name":"Eve"}}""".formatted(wolf));

			JsonObject pat = bob.expect("pat");
			assertEquals(wolf.toString(), pat.getAsJsonObject("entity").get("uuid").getAsString());
			assertEquals(42, pat.getAsJsonObject("entity").get("id").getAsInt());
			assertEquals("minecraft:wolf", pat.getAsJsonObject("entity").get("type").getAsString());
			assertEquals("Alice", pat.getAsJsonObject("who").get("name").getAsString());
			assertEquals(alice.uuid.toString(), pat.getAsJsonObject("who").get("uuid").getAsString());
			assertEquals(7, pat.getAsJsonObject("who").get("id").getAsInt());

			// The first pat which Alice receives is the one of Bob, not her own
			alice.assertNothingRelayedBeforeMarker(alice, bob);
		}
	}

	@Test
	void announcesConnectedPlayers() throws Exception {
		this.start(false);
		try (TestClient alice = TestClient.loggedIn(this.port, "Alice", PASSWORD)) {
			assertEquals(1, alice.expect("players").getAsJsonArray("players").size());
			try (TestClient bob = TestClient.loggedIn(this.port, "Bob", PASSWORD)) {
				assertEquals(2, alice.expect("players").getAsJsonArray("players").size());
				assertEquals(2, bob.expect("players").getAsJsonArray("players").size());
			}
			assertEquals(1, alice.expect("players").getAsJsonArray("players").size());
		}
	}

	@Test
	void rejectsWrongPassword() throws Exception {
		this.start(false);
		try (TestClient alice = new TestClient(this.port, "Alice")) {
			alice.login("wrong");
			assertEquals(CloseCode.WRONG_PASSWORD, alice.expectClose());
		}
	}

	@Test
	void ignoresPatsBeforeLogin() throws Exception {
		this.start(false);
		try (TestClient stranger = new TestClient(this.port, "Stranger");
		     TestClient alice = TestClient.loggedIn(this.port, "Alice", PASSWORD);
		     TestClient bob = TestClient.loggedIn(this.port, "Bob", PASSWORD)) {
			stranger.pat(UUID.randomUUID());
			stranger.assertNothingRelayedBeforeMarker(bob, alice);
		}
	}

	@Test
	void verifiesAccountsInOnlineMode() throws Exception {
		this.start(true);
		try (TestClient alice = new TestClient(this.port, "Alice");
		     TestClient eve = new TestClient(this.port, "Eve")) {
			String serverNonce = alice.expect("challenge").get("nonce").getAsString();
			this.joined.put("Alice", LoginProof.mojangServerId(serverNonce, TestClient.NONCE));
			alice.send("""
					{"type":"login","protocol":1,"mod":"1.3.3","name":"Alice","uuid":"%s","nonce":"%s","proof":"%s"}"""
					.formatted(alice.uuid, TestClient.NONCE, LoginProof.passwordProof(PASSWORD, serverNonce, TestClient.NONCE, "Alice")));
			// UUID comes from Mojang and not from the client
			assertEquals("11111111-2222-3333-4444-555555555555", alice.expect("welcome").getAsJsonObject("you").get("uuid").getAsString());

			eve.login(PASSWORD);
			assertEquals(CloseCode.NOT_VERIFIED, eve.expectClose());
		}
	}

	@Test
	void newConnectionReplacesOldOne() throws Exception {
		this.start(false);
		try (TestClient first = TestClient.loggedIn(this.port, "Alice", PASSWORD);
		     TestClient second = TestClient.loggedIn(this.port, "Alice", PASSWORD);
		     TestClient bob = TestClient.loggedIn(this.port, "Bob", PASSWORD)) {
			assertEquals(CloseCode.REPLACED, first.expectClose());
			second.pat(UUID.randomUUID());
			bob.expect("pat");
			assertEquals(2, this.gateway.getServer().getPlayers().size());
		}
	}

	@Test
	void appliesPlayerList() throws Exception {
		this.start(false);
		try (TestClient alice = TestClient.loggedIn(this.port, "Alice", PASSWORD);
		     TestClient bob = TestClient.loggedIn(this.port, "Bob", PASSWORD);
		     TestClient carl = TestClient.loggedIn(this.port, "Carl", PASSWORD)) {
			this.commands.execute("patpat list set blacklist");
			this.commands.execute("list add alice");
			alice.pat(UUID.randomUUID());
			alice.send("{\"type\":\"unknown\"}");
			alice.assertNothingRelayedBeforeMarker(carl, bob);

			this.commands.execute("list set WHITELIST");
			UUID wolf = UUID.randomUUID();
			bob.pat(UUID.randomUUID());
			alice.pat(wolf);
			assertEquals(wolf.toString(), carl.expect("pat").getAsJsonObject("entity").get("uuid").getAsString());
		}
		assertEquals(alice() + " Alice\n", Files.readString(this.directory.resolve("player-list.txt")));
	}

	private static UUID alice() {
		return UUID.nameUUIDFromBytes("Alice".getBytes());
	}

	@Test
	void appliesRateLimit() throws Exception {
		this.start(false);
		this.commands.execute("ratelimit set limit 3");
		this.commands.execute("ratelimit set interval 1hour");
		this.commands.execute("ratelimit enable");
		try (TestClient alice = TestClient.loggedIn(this.port, "Alice", PASSWORD);
		     TestClient bob = TestClient.loggedIn(this.port, "Bob", PASSWORD);
		     TestClient carl = TestClient.loggedIn(this.port, "Carl", PASSWORD)) {
			for (int i = 0; i < 10; i++) {
				alice.pat(UUID.randomUUID());
			}
			for (int i = 0; i < 3; i++) {
				assertEquals("Alice", carl.expect("pat").getAsJsonObject("who").get("name").getAsString());
			}
			alice.assertNothingRelayedBeforeMarker(carl, bob);
		}
	}

	@Test
	void patsFromConsole() throws Exception {
		this.start(false);
		try (TestClient alice = TestClient.loggedIn(this.port, "Alice", PASSWORD)) {
			this.commands.execute("pat Alice");
			JsonObject pat = alice.expect("pat");
			assertEquals(alice.uuid.toString(), pat.getAsJsonObject("entity").get("uuid").getAsString());
			assertFalse(pat.has("who"));
			this.commands.execute("kick Alice");
			assertEquals(CloseCode.KICKED, alice.expectClose());
		}
	}

	@Test
	void closesOnInvalidMessages() throws Exception {
		this.start(false);
		for (String message : List.of("no json", "[]", "{}", "[".repeat(4000), "{\"type\":\"pat\"}",
				"{\"type\":\"pat\",\"selfId\":1,\"entity\":{\"uuid\":\"x\",\"id\":1,\"type\":\"minecraft:wolf\"}}",
				"{\"type\":\"pat\",\"selfId\":1e99,\"entity\":{\"uuid\":\"" + UUID.randomUUID() + "\",\"id\":1,\"type\":\"minecraft:wolf\"}}")) {
			try (TestClient alice = TestClient.loggedIn(this.port, "Alice", PASSWORD)) {
				alice.send(message);
				assertEquals(CloseCode.PROTOCOL_ERROR, alice.expectClose(), message);
			}
		}
		try (TestClient alice = new TestClient(this.port, "Alice")) {
			alice.send("{\"type\":\"login\",\"protocol\":2}");
			assertEquals(CloseCode.PROTOCOL_ERROR, alice.expectClose());
		}
		// Nicknames end up in logs and chats, so formatting codes and line breaks must not get through
		try (TestClient evil = new TestClient(this.port, "a\\n§cEvil")) {
			evil.login(PASSWORD);
			assertEquals(CloseCode.PROTOCOL_ERROR, evil.expectClose());
		}
	}

	@Test
	void rejectsHugeMessages() throws Exception {
		this.start(false);
		try (TestClient alice = TestClient.loggedIn(this.port, "Alice", PASSWORD)) {
			alice.send("x".repeat(10_000));
			assertEquals(1009, alice.expectClose());
		}
	}

	@Test
	void reportsUsedPort() throws Exception {
		this.start(false);
		Path other = Files.createDirectory(this.directory.resolve("other"));
		GatewayConfig config = new GatewayConfig();
		config.host = "127.0.0.1";
		config.port = this.port;
		config.save(other);
		Gateway second = new Gateway(other, new MojangApi());
		assertThrows(java.io.IOException.class, second::start);
	}
}
