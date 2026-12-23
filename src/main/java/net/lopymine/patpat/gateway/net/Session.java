package net.lopymine.patpat.gateway.net;

import net.lopymine.patpat.gateway.auth.*;
import org.java_websocket.WebSocket;
import org.java_websocket.exceptions.WebsocketNotConnectedException;

/** One connected client. */
final class Session {

	private static final long SECOND_IN_NANOS = 1_000_000_000L;

	final WebSocket socket;
	final String nonce = LoginProof.randomNonce();

	/** Set as soon as the client sent its login, so that it can't log in twice. */
	boolean loginReceived;
	/** Not null after a successful login. */
	volatile PlayerProfile profile;
	volatile String modVersion = "unknown";
	/** Guarded by the player map of the gateway. */
	boolean closed;

	private long windowStart = System.nanoTime();
	private int messagesInWindow;

	Session(WebSocket socket) {
		this.socket = socket;
	}

	/** @return how many messages the client sent during the current second, including this one */
	int countMessage() {
		long now = System.nanoTime();
		if (now - this.windowStart >= SECOND_IN_NANOS) {
			this.windowStart      = now;
			this.messagesInWindow = 0;
		}
		return ++this.messagesInWindow;
	}

	void send(String message) {
		// The socket can be closed by the other side at any time, there is nobody left to notify then
		try {
			this.socket.send(message);
		} catch (WebsocketNotConnectedException ignored) {
			// onClose cleans up
		}
	}
}
