package net.lopymine.patpat.gateway.auth;

import com.google.gson.*;
import java.io.IOException;
import java.net.*;
import java.net.http.*;
import java.net.http.HttpResponse.BodyHandlers;
import java.nio.charset.StandardCharsets;
import java.time.Duration;
import java.util.*;
import java.util.concurrent.*;

/** The two Mojang requests which the gateway needs. */
public class MojangApi {

	private static final Duration TIMEOUT = Duration.ofSeconds(10);

	private final HttpClient client = HttpClient.newBuilder().connectTimeout(TIMEOUT).build();
	private final String sessionHost;
	private final String apiHost;

	public MojangApi() {
		this("https://sessionserver.mojang.com", "https://api.mojang.com");
	}

	public MojangApi(String sessionHost, String apiHost) {
		this.sessionHost = sessionHost;
		this.apiHost     = apiHost;
	}

	/**
	 * Checks that the player joined the server id with their account.
	 *
	 * @return the verified profile, empty if Mojang doesn't confirm it; fails if Mojang can't be reached
	 */
	public CompletableFuture<Optional<PlayerProfile>> hasJoined(String name, String serverId) {
		return this.getProfile("%s/session/minecraft/hasJoined?username=%s&serverId=%s".formatted(this.sessionHost, encode(name), encode(serverId)));
	}

	/** Looks up a player by the nickname. */
	public CompletableFuture<Optional<PlayerProfile>> findPlayer(String name) {
		return this.getProfile("%s/users/profiles/minecraft/%s".formatted(this.apiHost, encode(name)));
	}

	private CompletableFuture<Optional<PlayerProfile>> getProfile(String url) {
		HttpRequest request = HttpRequest.newBuilder(URI.create(url)).timeout(TIMEOUT).build();
		return this.client.sendAsync(request, BodyHandlers.ofString()).thenApply(response -> switch (response.statusCode()) {
			case 200 -> Optional.of(parseProfile(response.body()));
			case 204, 403, 404 -> Optional.empty();
			default -> throw new CompletionException(new IOException("Mojang answered with status " + response.statusCode()));
		});
	}

	private static PlayerProfile parseProfile(String body) {
		JsonObject json = JsonParser.parseString(body).getAsJsonObject();
		String id = json.get("id").getAsString().replace("-", "");
		UUID uuid = new UUID(Long.parseUnsignedLong(id.substring(0, 16), 16), Long.parseUnsignedLong(id.substring(16), 16));
		return new PlayerProfile(uuid, json.get("name").getAsString());
	}

	private static String encode(String value) {
		return URLEncoder.encode(value, StandardCharsets.UTF_8);
	}
}
