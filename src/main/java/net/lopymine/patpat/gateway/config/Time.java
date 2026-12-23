package net.lopymine.patpat.gateway.config;

import com.google.gson.*;
import java.lang.reflect.Type;
import java.time.Duration;
import java.util.Locale;
import java.util.regex.*;

/** Time interval like "1sec", "5s", "2min", "1hour" or "1day", same format as in the PatPat plugin. */
public record Time(int value, Unit unit) {

	private static final Pattern PATTERN = Pattern.compile("(\\d{1,9})([a-z]*)");

	public static Time of(String text) {
		Matcher matcher = PATTERN.matcher(text.strip().toLowerCase(Locale.ROOT));
		if (!matcher.matches()) {
			throw new IllegalArgumentException("'%s' is not a time, use for example: 15, 30s, 20min, 1hour, 2day".formatted(text));
		}
		return new Time(Integer.parseInt(matcher.group(1)), Unit.of(matcher.group(2)));
	}

	public Duration toDuration() {
		return Duration.ofSeconds((long) this.value * this.unit.seconds);
	}

	@Override
	public String toString() {
		return this.value + this.unit.suffix;
	}

	public enum Unit {
		SECONDS("sec", 1),
		MINUTES("min", 60),
		HOURS("hour", 60 * 60),
		DAYS("day", 24 * 60 * 60);

		private final String suffix;
		private final int seconds;

		Unit(String suffix, int seconds) {
			this.suffix  = suffix;
			this.seconds = seconds;
		}

		private static Unit of(String suffix) {
			return switch (suffix) {
				case "", "s", "sec", "second", "seconds" -> SECONDS;
				case "m", "min", "minute", "minutes" -> MINUTES;
				case "h", "hour", "hours" -> HOURS;
				case "d", "day", "days" -> DAYS;
				default -> throw new IllegalArgumentException("'%s' is not a time unit, use sec, min, hour or day".formatted(suffix));
			};
		}
	}

	public static class Adapter implements JsonSerializer<Time>, JsonDeserializer<Time> {

		@Override
		public Time deserialize(JsonElement json, Type type, JsonDeserializationContext context) {
			try {
				return Time.of(json.getAsString());
			} catch (IllegalArgumentException e) {
				throw new JsonParseException(e.getMessage(), e);
			}
		}

		@Override
		public JsonElement serialize(Time time, Type type, JsonSerializationContext context) {
			return new JsonPrimitive(time.toString());
		}
	}
}
