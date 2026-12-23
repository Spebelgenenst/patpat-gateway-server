package net.lopymine.patpat.gateway.net;

import com.google.gson.JsonObject;
import java.net.InetSocketAddress;
import java.util.*;
import java.util.concurrent.*;
import net.lopymine.patpat.gateway.GatewayLog;
import net.lopymine.patpat.gateway.auth.*;
import net.lopymine.patpat.gateway.config.*;
import net.lopymine.patpat.gateway.net.Messages.*;
import net.lopymine.patpat.gateway.ratelimit.RateLimiter;
import org.java_websocket.WebSocket;
import org.java_websocket.drafts.Draft_6455;
import org.java_websocket.handshake.ClientHandshake;
import org.java_websocket.server.WebSocketServer;

/**
 * Relays pats between all connected players.
 * <p>
 * The gateway doesn't know on which Minecraft server the players are. It sends every pat to everybody else and the
 * mod shows it only if the patted entity exists in the world of the receiver.
 */
public class GatewayServer extends WebSocketServer {

	private static final int MAX_MESSAGE_SIZE = 4096;
	private static final int MAX_UNAUTHENTICATED = 32;
	private static final int LOGIN_TIMEOUT_SECONDS = 20;
	private static final int PING_INTERVAL_SECONDS = 30;
	/** More messages are ignored, the mod itself allows only 5 pats per second (more in the PvP mode). */
	private static final int MAX_MESSAGES_PER_SECOND = 40;
	private static final int KICK_MESSAGES_PER_SECOND = 400;

	private final MojangApi mojang;
	private final PlayerList playerList;
	private final RateLimiter rateLimiter;
	private final Map<UUID, Session> players = new ConcurrentHashMap<>();
	private final ScheduledExecutorService scheduler = Executors.newSingleThreadScheduledExecutor(
			Thread.ofPlatform().name("patpat-login-timeout").daemon().factory()
	);
	private final CompletableFuture<Integer> started = new CompletableFuture<>();
	private volatile GatewayConfig config;

	public GatewayServer(GatewayConfig config, PlayerList playerList, RateLimiter rateLimiter, MojangApi mojang) {
		super(new InetSocketAddress(config.host, config.port), List.of(new Draft_6455(List.of(), MAX_MESSAGE_SIZE)));
		this.config      = config;
		this.playerList  = playerList;
		this.rateLimiter = rateLimiter;
		this.mojang      = mojang;
		this.setReuseAddr(true);
		this.setTcpNoDelay(true);
		this.setConnectionLostTimeout(PING_INTERVAL_SECONDS);
	}

	/** Completes with the port as soon as the gateway accepts connections. */
	public CompletableFuture<Integer> getStarted() {
		return this.started;
	}

	public void setConfig(GatewayConfig config) {
		this.config = config;
	}

	public List<PlayerProfile> getPlayers() {
		return this.players.values().stream()
				.map(session -> session.profile)
				.sorted(Comparator.comparing(PlayerProfile::name, String.CASE_INSENSITIVE_ORDER))
				.toList();
	}

	public Optional<PlayerProfile> findPlayer(String nameOrUuid) {
		return this.getPlayers().stream()
				.filter(profile -> profile.name().equalsIgnoreCase(nameOrUuid) || profile.uuid().toString().equalsIgnoreCase(nameOrUuid))
				.findFirst();
	}

	public boolean kick(UUID uuid) {
		Session session = this.players.get(uuid);
		if (session == null) {
			return false;
		}
		session.socket.close(CloseCode.KICKED, "Kicked from the gateway");
		return true;
	}

	/** Shows a pat to everybody, without the checks for pats of players. */
	public void patFromConsole(PlayerProfile patted, PlayerProfile who) {
		PattedEntity entity = new PattedEntity(patted.uuid(), Messages.UNKNOWN_ENTITY_ID, "minecraft:player");
		String message = Messages.pat(entity, who, Messages.UNKNOWN_ENTITY_ID);
		this.players.values().forEach(session -> session.send(message));
	}

	@Override
	public void onStart() {
		this.started.complete(this.getPort());
	}

	@Override
	public void onOpen(WebSocket socket, ClientHandshake handshake) {
		Session session = new Session(socket);
		socket.setAttachment(session);

		if (this.getConnections().size() > this.players.size() + MAX_UNAUTHENTICATED) {
			socket.close(CloseCode.GATEWAY_FULL, "Too many connections");
			return;
		}

		GatewayConfig current = this.config;
		session.send(Messages.challenge(session.nonce, current.onlineMode, !current.password.isEmpty()));
		this.scheduler.schedule(() -> {
			if (session.profile == null && socket.isOpen()) {
				socket.close(CloseCode.LOGIN_TIMEOUT, "Login took too long");
			}
		}, LOGIN_TIMEOUT_SECONDS, TimeUnit.SECONDS);
	}

	@Override
	public void onMessage(WebSocket socket, String text) {
		Session session = socket.getAttachment();
		int messages = session.countMessage();
		if (messages > KICK_MESSAGES_PER_SECOND) {
			socket.close(CloseCode.TOO_MANY_MESSAGES, "Too many messages");
			return;
		}
		if (messages > MAX_MESSAGES_PER_SECOND) {
			return;
		}

		try {
			JsonObject json = Messages.parse(text);
			String type = Messages.getType(json);
			if (session.profile != null) {
				// Unknown types are ignored, so that newer mods can send optional messages
				if (type.equals("pat")) {
					this.handlePat(session, Messages.readPat(json));
				}
			} else if (type.equals("login") && !session.loginReceived) {
				session.loginReceived = true;
				this.handleLogin(session, Messages.readLogin(json));
			}
		} catch (InvalidMessageException e) {
			GatewayLog.debug("Invalid message from {}: {}", describe(session), e.getMessage());
			socket.close(CloseCode.PROTOCOL_ERROR, "Invalid message: " + e.getMessage());
		}
	}

	private void handleLogin(Session session, Login login) {
		if (login.protocol() != Messages.PROTOCOL_VERSION) {
			session.socket.close(CloseCode.PROTOCOL_ERROR, login.protocol() > Messages.PROTOCOL_VERSION ? "The gateway is outdated" : "Your mod is outdated");
			return;
		}

		GatewayConfig current = this.config;
		String name = login.profile().name();
		if (!current.password.isEmpty()) {
			String expected = LoginProof.passwordProof(current.password, session.nonce, login.nonce(), name);
			if (!LoginProof.matches(expected, login.proof())) {
				GatewayLog.info("{} tried to connect with a wrong password from {}", name, session.socket.getRemoteSocketAddress());
				session.socket.close(CloseCode.WRONG_PASSWORD, "Wrong password");
				return;
			}
		}

		session.modVersion = login.mod();
		if (!current.onlineMode) {
			this.finishLogin(session, login.profile());
			return;
		}

		this.mojang.hasJoined(name, LoginProof.mojangServerId(session.nonce, login.nonce())).whenComplete((profile, error) -> {
			if (error != null) {
				GatewayLog.warn("Failed to verify {}: {}", name, error.toString());
				session.socket.close(CloseCode.MOJANG_UNAVAILABLE, "Mojang session servers are unavailable");
			} else if (profile.isEmpty()) {
				GatewayLog.info("Mojang didn't confirm the account of {} from {}", name, session.socket.getRemoteSocketAddress());
				session.socket.close(CloseCode.NOT_VERIFIED, "Failed to verify your Minecraft account");
			} else {
				this.finishLogin(session, profile.get());
			}
		});
	}

	private void finishLogin(Session session, PlayerProfile profile) {
		Session previous;
		synchronized (this.players) {
			if (session.closed) {
				return;
			}
			if (!this.players.containsKey(profile.uuid()) && this.players.size() >= this.config.maxPlayers) {
				session.socket.close(CloseCode.GATEWAY_FULL, "The gateway is full");
				return;
			}
			session.profile = profile;
			previous        = this.players.put(profile.uuid(), session);
			session.send(Messages.welcome(profile));
		}
		if (previous != null) {
			previous.socket.close(CloseCode.REPLACED, "Connected from another game");
		}
		GatewayLog.info("{} connected (mod {}), {} online", profile.name(), session.modVersion, this.players.size());
		this.broadcastPlayers();
	}

	private void handlePat(Session session, Pat pat) {
		PlayerProfile who = session.profile;
		if (pat.entity().uuid().equals(who.uuid())) {
			return;
		}
		if (!this.isAllowedByList(who.uuid())) {
			GatewayLog.debug("Ignored pat from {}: not allowed by the player list", who.name());
			return;
		}
		if (!this.rateLimiter.tryPat(who.uuid())) {
			GatewayLog.debug("Ignored pat from {}: rate limit", who.name());
			return;
		}

		GatewayLog.debug("{} patted {} {}", who.name(), pat.entity().type(), pat.entity().uuid());
		String message = Messages.pat(pat.entity(), who, pat.selfId());
		for (Session receiver : this.players.values()) {
			if (receiver != session) {
				receiver.send(message);
			}
		}
	}

	private boolean isAllowedByList(UUID uuid) {
		return switch (this.config.listMode) {
			case DISABLED -> true;
			case WHITELIST -> this.playerList.contains(uuid);
			case BLACKLIST -> !this.playerList.contains(uuid);
		};
	}

	private void broadcastPlayers() {
		// Synchronized, otherwise clients could receive an outdated list last
		synchronized (this.players) {
			String message = Messages.players(this.getPlayers());
			this.players.values().forEach(session -> session.send(message));
		}
	}

	@Override
	public void onClose(WebSocket socket, int code, String reason, boolean remote) {
		Session session = socket.getAttachment();
		if (session == null) {
			return;
		}
		boolean removed;
		synchronized (this.players) {
			session.closed = true;
			PlayerProfile profile = session.profile;
			// Isn't removed if the player already has a newer connection
			removed = profile != null && this.players.remove(profile.uuid(), session);
		}
		if (removed) {
			GatewayLog.info("{} disconnected, {} online", session.profile.name(), this.players.size());
			this.broadcastPlayers();
		}
	}

	@Override
	public void onError(WebSocket socket, Exception e) {
		if (socket == null) {
			// Not related to a client, for example the port is already in use
			if (!this.started.completeExceptionally(e)) {
				GatewayLog.error("Gateway error", e);
			}
			return;
		}
		GatewayLog.debug("Connection error from {}: {}", describe(socket.getAttachment()), e.toString());
	}

	@Override
	public void stop(int timeout, String closeMessage) throws InterruptedException {
		this.scheduler.shutdownNow();
		super.stop(timeout, closeMessage);
	}

	private static String describe(Session session) {
		if (session == null) {
			return "unknown";
		}
		PlayerProfile profile = session.profile;
		return profile != null ? profile.name() : String.valueOf(session.socket.getRemoteSocketAddress());
	}
}
