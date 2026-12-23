package net.lopymine.patpat.gateway.config;

import com.google.gson.*;
import com.google.gson.annotations.JsonAdapter;
import java.io.*;
import java.nio.charset.StandardCharsets;
import java.nio.file.*;
import java.security.SecureRandom;
import java.util.Base64;

/** The {@code config.json} of the gateway. */
public class GatewayConfig {

	public static final String FILENAME = "config.json";
	public static final int DEFAULT_PORT = 25580;

	private static final Gson GSON = new GsonBuilder().setPrettyPrinting().disableHtmlEscaping().create();

	/** Address to listen on, "0.0.0.0" means every network interface. */
	public String host = "0.0.0.0";
	public int port = DEFAULT_PORT;
	/** Check with Mojang that players really own the account they connect with. */
	public boolean onlineMode = true;
	/** Password which players have to enter in the mod, empty for no password. */
	public String password = "";
	public int maxPlayers = 50;
	public boolean debug = false;
	public ListMode listMode = ListMode.DISABLED;
	public RateLimit rateLimit = new RateLimit();

	public static class RateLimit {

		public boolean enabled = false;
		public int tokenLimit = 20;
		public int tokenIncrement = 1;
		@JsonAdapter(Time.Adapter.class)
		public Time tokenInterval = new Time(1, Time.Unit.SECONDS);

	}

	/** Reads the config or creates it with a random password if it doesn't exist. */
	public static GatewayConfig load(Path directory) throws IOException {
		Path file = directory.resolve(FILENAME);
		if (!Files.exists(file)) {
			GatewayConfig config = new GatewayConfig();
			config.password = generatePassword();
			config.save(directory);
			return config;
		}

		GatewayConfig config;
		try (Reader reader = Files.newBufferedReader(file, StandardCharsets.UTF_8)) {
			config = GSON.fromJson(reader, GatewayConfig.class);
		} catch (JsonParseException e) {
			throw new IOException("%s is not valid: %s".formatted(file, e.getMessage()), e);
		}
		if (config == null) {
			throw new IOException("%s is empty, fix it or delete it to create a new one".formatted(file));
		}
		config.validate(file);
		return config;
	}

	public void save(Path directory) throws IOException {
		Files.createDirectories(directory);
		writeAtomically(directory.resolve(FILENAME), GSON.toJson(this) + "\n");
	}

	private void validate(Path file) throws IOException {
		// Gson sets null for unknown enum values and for explicit nulls
		check(this.host != null && !this.host.isBlank(), file, "'host' must not be empty");
		check(this.port >= 0 && this.port <= 65535, file, "'port' must be between 0 and 65535");
		check(this.maxPlayers > 0, file, "'maxPlayers' must be at least 1");
		check(this.listMode != null, file, "'listMode' must be DISABLED, WHITELIST or BLACKLIST");
		check(this.rateLimit != null, file, "'rateLimit' must not be null");
		check(this.rateLimit.tokenLimit > 0, file, "'rateLimit.tokenLimit' must be at least 1");
		check(this.rateLimit.tokenIncrement > 0, file, "'rateLimit.tokenIncrement' must be at least 1");
		check(this.rateLimit.tokenInterval != null && this.rateLimit.tokenInterval.value() > 0, file, "'rateLimit.tokenInterval' must be at least 1sec");
		if (this.password == null) {
			this.password = "";
		}
	}

	private static void check(boolean valid, Path file, String message) throws IOException {
		if (!valid) {
			throw new IOException("%s is not valid: %s".formatted(file, message));
		}
	}

	private static String generatePassword() {
		byte[] bytes = new byte[12];
		new SecureRandom().nextBytes(bytes);
		return Base64.getUrlEncoder().withoutPadding().encodeToString(bytes);
	}

	static void writeAtomically(Path file, String content) throws IOException {
		Path temp = file.resolveSibling(file.getFileName() + ".tmp");
		Files.writeString(temp, content, StandardCharsets.UTF_8);
		Files.move(temp, file, StandardCopyOption.REPLACE_EXISTING);
	}
}
