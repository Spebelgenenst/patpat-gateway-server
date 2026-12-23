package net.lopymine.patpat.gateway;

import org.slf4j.Logger;
import org.slf4j.LoggerFactory;

/** Small logging facade, so that debug output can be switched on by the config at runtime. */
public final class GatewayLog {

	private static final Logger LOGGER = LoggerFactory.getLogger("PatPatGateway");
	private static volatile boolean debugEnabled;

	private GatewayLog() {
	}

	public static void setDebugEnabled(boolean enabled) {
		debugEnabled = enabled;
	}

	public static void info(String message, Object... args) {
		LOGGER.info(message, args);
	}

	public static void warn(String message, Object... args) {
		LOGGER.warn(message, args);
	}

	public static void error(String message, Object... args) {
		LOGGER.error(message, args);
	}

	public static void debug(String message, Object... args) {
		if (debugEnabled) {
			LOGGER.info("[debug] " + message, args);
		}
	}
}
