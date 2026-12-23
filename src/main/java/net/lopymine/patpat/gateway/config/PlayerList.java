package net.lopymine.patpat.gateway.config;

import java.io.IOException;
import java.nio.charset.StandardCharsets;
import java.nio.file.*;
import java.util.*;
import java.util.stream.Collectors;
import net.lopymine.patpat.gateway.GatewayLog;

/** The {@code player-list.txt}, one "uuid nickname" pair per line, same format as in the PatPat plugin. */
public class PlayerList {

	public static final String FILENAME = "player-list.txt";

	private final Path file;
	private Map<UUID, String> nicknameByUuid = new LinkedHashMap<>();

	public PlayerList(Path directory) {
		this.file = directory.resolve(FILENAME);
	}

	public synchronized void reload() throws IOException {
		Map<UUID, String> players = new LinkedHashMap<>();
		if (Files.exists(this.file)) {
			int lineNumber = 0;
			for (String line : Files.readAllLines(this.file, StandardCharsets.UTF_8)) {
				lineNumber++;
				if (line.isBlank()) {
					continue;
				}
				String[] parts = line.strip().split("\\s+", 2);
				try {
					players.put(UUID.fromString(parts[0]), parts.length > 1 ? parts[1] : "?");
				} catch (IllegalArgumentException e) {
					GatewayLog.warn("Skipping line {} in {}: '{}' is not a UUID", lineNumber, this.file, parts[0]);
				}
			}
		}
		this.nicknameByUuid = players;
	}

	public synchronized boolean contains(UUID uuid) {
		return this.nicknameByUuid.containsKey(uuid);
	}

	/** @return false if the player was already in the list with the same nickname */
	public synchronized boolean add(UUID uuid, String nickname) throws IOException {
		boolean changed = !nickname.equals(this.nicknameByUuid.put(uuid, nickname));
		if (changed) {
			this.save();
		}
		return changed;
	}

	/** @param player nickname or UUID */
	public synchronized boolean remove(String player) throws IOException {
		boolean changed = this.nicknameByUuid.entrySet().removeIf(entry ->
				entry.getValue().equalsIgnoreCase(player) || entry.getKey().toString().equalsIgnoreCase(player));
		if (changed) {
			this.save();
		}
		return changed;
	}

	public synchronized Collection<String> getNicknames() {
		return List.copyOf(this.nicknameByUuid.values());
	}

	private void save() throws IOException {
		GatewayConfig.writeAtomically(this.file, this.nicknameByUuid.entrySet().stream()
				.map(entry -> entry.getKey() + " " + entry.getValue() + "\n")
				.collect(Collectors.joining()));
	}
}
