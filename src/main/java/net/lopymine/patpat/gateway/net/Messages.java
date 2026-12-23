package net.lopymine.patpat.gateway.net;

import com.google.gson.*;
import java.util.*;
import java.util.regex.Pattern;
import net.lopymine.patpat.gateway.auth.PlayerProfile;


/** Reads and writes the JSON messages, see PROTOCOL.md. */
public final class Messages {

	public static final int PROTOCOL_VERSION = 1;
	public static final int UNKNOWN_ENTITY_ID = -1;

	private static final Pattern NAME = Pattern.compile("\\w{1,16}");
	private static final Pattern NONCE = Pattern.compile("[0-9a-f]{32}");
	private static final Pattern ENTITY_TYPE = Pattern.compile("[a-z0-9_.-]{1,64}:[a-z0-9_./-]{1,64}");

	private Messages() {
	}

	/** Thrown if a client sends something that doesn't follow the protocol. */
	public static class InvalidMessageException extends Exception {

		public InvalidMessageException(String message) {
			super(message);
		}
	}

	public record Login(int protocol, String mod, PlayerProfile profile, String nonce, String proof) {
	}

	public record Pat(PattedEntity entity, int selfId) {
	}

	// Client -> gateway

	public static JsonObject parse(String text) throws InvalidMessageException {
		try {
			return JsonParser.parseString(text).getAsJsonObject();
		} catch (RuntimeException | StackOverflowError e) {
			throw new InvalidMessageException("not a JSON object");
		}
	}

	public static String getType(JsonObject json) throws InvalidMessageException {
		return getString(json, "type");
	}

	public static Login readLogin(JsonObject json) throws InvalidMessageException {
		int protocol = getInt(json, "protocol");
		if (protocol != PROTOCOL_VERSION) {
			// Other fields may look different in other versions
			return new Login(protocol, "", new PlayerProfile(new UUID(0, 0), ""), "", "");
		}
		String name = getMatching(json, "name", NAME);
		String nonce = getMatching(json, "nonce", NONCE);
		String mod = json.has("mod") ? getString(json, "mod").replaceAll("[^\\w.+-]", "?") : "unknown";
		String proof = json.has("proof") ? getString(json, "proof") : "";
		return new Login(protocol, mod, new PlayerProfile(getUuid(json, "uuid"), name), nonce, proof);
	}

	public static Pat readPat(JsonObject json) throws InvalidMessageException {
		if (!(json.get("entity") instanceof JsonObject entity)) {
			throw new InvalidMessageException("'entity' is missing");
		}
		return new Pat(
				new PattedEntity(getUuid(entity, "uuid"), getInt(entity, "id"), getMatching(entity, "type", ENTITY_TYPE)),
				getInt(json, "selfId")
		);
	}

	// Gateway -> client

	public static String challenge(String nonce, boolean onlineMode, boolean passwordRequired) {
		JsonObject json = create("challenge");
		json.addProperty("protocol", PROTOCOL_VERSION);
		json.addProperty("nonce", nonce);
		json.addProperty("onlineMode", onlineMode);
		json.addProperty("password", passwordRequired);
		return json.toString();
	}

	public static String welcome(PlayerProfile profile) {
		JsonObject json = create("welcome");
		json.add("you", writeProfile(profile));
		return json.toString();
	}

	public static String players(Collection<PlayerProfile> profiles) {
		JsonArray players = new JsonArray();
		profiles.forEach(profile -> players.add(writeProfile(profile)));
		JsonObject json = create("players");
		json.add("players", players);
		return json.toString();
	}

	/** @param who null if the pat comes from the console */
	public static String pat(PattedEntity entity, PlayerProfile who, int whoId) {
		JsonObject entityJson = new JsonObject();
		entityJson.addProperty("uuid", entity.uuid().toString());
		entityJson.addProperty("id", entity.id());
		entityJson.addProperty("type", entity.type());

		JsonObject json = create("pat");
		json.add("entity", entityJson);
		if (who != null) {
			JsonObject whoJson = writeProfile(who);
			whoJson.addProperty("id", whoId);
			json.add("who", whoJson);
		}
		return json.toString();
	}

	private static JsonObject create(String type) {
		JsonObject json = new JsonObject();
		json.addProperty("type", type);
		return json;
	}

	private static JsonObject writeProfile(PlayerProfile profile) {
		JsonObject json = new JsonObject();
		json.addProperty("uuid", profile.uuid().toString());
		json.addProperty("name", profile.name());
		return json;
	}

	private static String getString(JsonObject json, String key) throws InvalidMessageException {
		if (json.get(key) instanceof JsonPrimitive primitive && primitive.isString()) {
			return primitive.getAsString();
		}
		throw new InvalidMessageException("'%s' is missing or not a string".formatted(key));
	}

	private static String getMatching(JsonObject json, String key, Pattern pattern) throws InvalidMessageException {
		String value = getString(json, key);
		if (!pattern.matcher(value).matches()) {
			throw new InvalidMessageException("'%s' is not valid".formatted(key));
		}
		return value;
	}

	private static int getInt(JsonObject json, String key) throws InvalidMessageException {
		if (json.get(key) instanceof JsonPrimitive primitive && primitive.isNumber()) {
			try {
				return Integer.parseInt(primitive.getAsString());
			} catch (NumberFormatException e) {
				throw new InvalidMessageException("'%s' is not an integer".formatted(key));
			}
		}
		throw new InvalidMessageException("'%s' is missing or not a number".formatted(key));
	}

	private static UUID getUuid(JsonObject json, String key) throws InvalidMessageException {
		String value = getString(json, key);
		if (value.length() == 36) {
			try {
				return UUID.fromString(value);
			} catch (IllegalArgumentException ignored) {
				// Handled below
			}
		}
		throw new InvalidMessageException("'%s' is not a UUID".formatted(key));
	}
}
