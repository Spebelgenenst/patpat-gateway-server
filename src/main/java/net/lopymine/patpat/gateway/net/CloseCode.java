package net.lopymine.patpat.gateway.net;

/** WebSocket close codes. The mod doesn't reconnect by itself after the codes 4000 - 4099. */
public final class CloseCode {

	/** The client doesn't follow the protocol or uses another protocol version. */
	public static final int PROTOCOL_ERROR = 4000;
	public static final int WRONG_PASSWORD = 4001;
	/** Mojang didn't confirm that the player owns the account. */
	public static final int NOT_VERIFIED = 4002;
	/** The same player connected from somewhere else. */
	public static final int REPLACED = 4003;
	public static final int KICKED = 4004;

	public static final int GATEWAY_FULL = 4100;
	public static final int LOGIN_TIMEOUT = 4101;
	public static final int MOJANG_UNAVAILABLE = 4102;
	public static final int TOO_MANY_MESSAGES = 4103;

	private CloseCode() {
	}
}
