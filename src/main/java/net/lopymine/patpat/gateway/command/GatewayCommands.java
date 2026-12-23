package net.lopymine.patpat.gateway.command;

import java.io.IOException;
import java.util.*;
import java.util.concurrent.CompletionException;
import java.util.function.Consumer;
import java.util.stream.Collectors;
import net.lopymine.patpat.gateway.*;
import net.lopymine.patpat.gateway.auth.PlayerProfile;
import net.lopymine.patpat.gateway.config.*;
import net.lopymine.patpat.gateway.config.GatewayConfig.RateLimit;

/** Console commands, they work like {@code /patpat} of the PatPat plugin. */
public class GatewayCommands {

	private static final String HELP = """
			info                                        version and connected players
			pat <player> [<player>|console]             show a pat to everybody
			kick <player>                               disconnect a player
			list info                                   show the player list
			list set (DISABLED | WHITELIST | BLACKLIST) who can pat
			list add <nickname | uuid>
			list remove <nickname | uuid>
			ratelimit info [<player>]
			ratelimit (enable | disable)
			ratelimit set (limit | increment) <number>
			ratelimit set interval <time>               for example 1sec, 5min, 1hour
			reload                                      read config.json and player-list.txt again
			stop""";

	private final Gateway gateway;
	private final Consumer<String> output;

	public GatewayCommands(Gateway gateway, Consumer<String> output) {
		this.gateway = gateway;
		this.output  = output;
	}

	/** Thrown to answer with an error. */
	private static class CommandException extends Exception {

		private CommandException(String message) {
			super(message);
		}
	}

	public void execute(String line) {
		String stripped = line.strip();
		if (stripped.isEmpty()) {
			return;
		}
		List<String> args = new ArrayList<>(List.of(stripped.split("\\s+")));
		String first = args.getFirst().toLowerCase(Locale.ROOT);
		if (first.equals("/patpat") || first.equals("patpat")) {
			args.removeFirst();
		}
		try {
			this.run(new Arguments(args));
		} catch (CommandException e) {
			this.output.accept(e.getMessage());
		} catch (IOException e) {
			this.output.accept("Failed: " + e.getMessage());
		} catch (RuntimeException e) {
			GatewayLog.error("Command failed: {}", stripped, e);
		}
	}

	private void run(Arguments args) throws CommandException, IOException {
		switch (args.nextKeyword("help")) {
			case "help", "?" -> this.output.accept(HELP);
			case "info" -> this.info();
			case "pat" -> this.pat(args);
			case "kick" -> this.kick(args);
			case "list" -> this.list(args);
			case "ratelimit" -> this.rateLimit(args);
			case "reload" -> {
				this.gateway.reload();
				this.output.accept("Reloaded. Changes of 'host' and 'port' need a restart.");
			}
			default -> throw new CommandException("Unknown command, use 'help'");
		}
	}

	private void info() {
		List<PlayerProfile> players = this.gateway.getServer().getPlayers();
		this.output.accept("Version: " + GatewayMain.VERSION);
		this.output.accept("Online (%d/%d): %s".formatted(
				players.size(),
				this.gateway.getConfig().maxPlayers,
				players.stream().map(PlayerProfile::name).collect(Collectors.joining(", "))
		));
	}

	private void pat(Arguments args) throws CommandException {
		PlayerProfile patted = this.getOnlinePlayer(args.next("pat <player> [<player>|console]"));
		String whoArgument = args.nextOr("console");
		PlayerProfile who = whoArgument.equalsIgnoreCase("console") ? null : this.getOnlinePlayer(whoArgument);
		this.gateway.getServer().patFromConsole(patted, who);
		this.output.accept("Patted " + patted.name());
	}

	private void kick(Arguments args) throws CommandException {
		PlayerProfile player = this.getOnlinePlayer(args.next("kick <player>"));
		this.gateway.getServer().kick(player.uuid());
		this.output.accept("Kicked %s. Use 'list set BLACKLIST' and 'list add %s' to ignore their pats or change the password to lock them out."
				.formatted(player.name(), player.name()));
	}

	private void list(Arguments args) throws CommandException, IOException {
		PlayerList list = this.gateway.getPlayerList();
		GatewayConfig config = this.gateway.getConfig();
		switch (args.nextKeyword("info")) {
			case "info" -> {
				Collection<String> nicknames = list.getNicknames();
				this.output.accept("Mode: " + config.listMode);
				this.output.accept("Players (%d): %s".formatted(nicknames.size(), String.join(", ", nicknames)));
			}
			case "set" -> {
				String usage = "list set (DISABLED | WHITELIST | BLACKLIST)";
				String value = args.next(usage).toUpperCase(Locale.ROOT);
				config.listMode = Arrays.stream(ListMode.values())
						.filter(mode -> mode.name().equals(value))
						.findFirst()
						.orElseThrow(() -> new CommandException("Usage: " + usage));
				this.gateway.saveConfig();
				this.output.accept("List mode is now " + config.listMode);
			}
			case "add" -> {
				PlayerProfile player = this.lookupPlayer(args.next("list add <nickname | uuid>"));
				boolean added = list.add(player.uuid(), player.name());
				this.output.accept(added ? "Added %s (%s)".formatted(player.name(), player.uuid()) : player.name() + " is already in the list");
			}
			case "remove" -> {
				String player = args.next("list remove <nickname | uuid>");
				this.output.accept(list.remove(player) ? "Removed " + player : player + " is not in the list");
			}
			default -> throw new CommandException("Usage: list (info | set | add | remove)");
		}
	}

	private void rateLimit(Arguments args) throws CommandException, IOException {
		RateLimit limit = this.gateway.getConfig().rateLimit;
		switch (args.nextKeyword("info")) {
			case "info" -> {
				String name = args.nextOr(null);
				if (name != null) {
					PlayerProfile player = this.getOnlinePlayer(name);
					this.output.accept("%s has %d pats left".formatted(player.name(), this.gateway.getRateLimiter().getAvailablePats(player.uuid())));
					return;
				}
				this.output.accept("Rate limit: " + (limit.enabled ? "enabled" : "disabled"));
				this.output.accept("Limit: %d, increment: %d every %s".formatted(limit.tokenLimit, limit.tokenIncrement, limit.tokenInterval));
			}
			case "enable" -> this.setRateLimit(() -> limit.enabled = true, "Rate limit is now enabled");
			case "disable" -> this.setRateLimit(() -> limit.enabled = false, "Rate limit is now disabled");
			case "set" -> {
				String usage = "ratelimit set (limit | increment | interval) <value>";
				String option = args.next(usage).toLowerCase(Locale.ROOT);
				String value = args.next(usage);
				switch (option) {
					case "limit" -> {
						int number = parsePositive(value);
						this.setRateLimit(() -> limit.tokenLimit = number, "Limit is now " + number);
					}
					case "increment" -> {
						int number = parsePositive(value);
						this.setRateLimit(() -> limit.tokenIncrement = number, "Increment is now " + number);
					}
					case "interval" -> {
						Time time = parseTime(value);
						this.setRateLimit(() -> limit.tokenInterval = time, "Interval is now " + time);
					}
					default -> throw new CommandException("Usage: " + usage);
				}
			}
			default -> throw new CommandException("Usage: ratelimit (info | enable | disable | set)");
		}
	}

	private void setRateLimit(Runnable change, String message) throws IOException {
		change.run();
		this.gateway.saveConfig();
		this.output.accept(message);
	}

	private PlayerProfile getOnlinePlayer(String nameOrUuid) throws CommandException {
		return this.gateway.getServer().findPlayer(nameOrUuid)
				.orElseThrow(() -> new CommandException(nameOrUuid + " is not connected"));
	}

	/** Finds also players who aren't connected. */
	private PlayerProfile lookupPlayer(String nameOrUuid) throws CommandException {
		Optional<PlayerProfile> online = this.gateway.getServer().findPlayer(nameOrUuid);
		if (online.isPresent()) {
			return online.get();
		}
		try {
			return new PlayerProfile(UUID.fromString(nameOrUuid), "?");
		} catch (IllegalArgumentException ignored) {
			// It's a nickname
		}
		try {
			return this.gateway.getMojang().findPlayer(nameOrUuid).join()
					.orElseThrow(() -> new CommandException("There is no Minecraft account with the name " + nameOrUuid));
		} catch (CompletionException e) {
			throw new CommandException("Failed to look up %s (%s), try again or use the UUID".formatted(nameOrUuid, e.getCause()));
		}
	}

	private static int parsePositive(String value) throws CommandException {
		try {
			int number = Integer.parseInt(value);
			if (number >= 1) {
				return number;
			}
		} catch (NumberFormatException ignored) {
			// Handled below
		}
		throw new CommandException("'%s' is not a number greater than 0".formatted(value));
	}

	private static Time parseTime(String value) throws CommandException {
		try {
			Time time = Time.of(value);
			if (time.value() >= 1) {
				return time;
			}
		} catch (IllegalArgumentException e) {
			throw new CommandException(e.getMessage());
		}
		throw new CommandException("Interval must be at least 1sec");
	}

	private record Arguments(List<String> remaining) {

		private String next(String usage) throws CommandException {
			if (this.remaining.isEmpty()) {
				throw new CommandException("Usage: " + usage);
			}
			return this.remaining.removeFirst();
		}

		private String nextOr(String defaultValue) {
			return this.remaining.isEmpty() ? defaultValue : this.remaining.removeFirst();
		}

		private String nextKeyword(String defaultValue) {
			return this.nextOr(defaultValue).toLowerCase(Locale.ROOT);
		}
	}
}
