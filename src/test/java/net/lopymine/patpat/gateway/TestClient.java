package net.lopymine.patpat.gateway;

import com.google.gson.*;
import java.net.URI;
import java.net.http.*;
import java.util.UUID;
import java.util.concurrent.*;
import net.lopymine.patpat.gateway.auth.LoginProof;

/** Talks to the gateway like the mod does. */
class TestClient implements WebSocket.Listener, AutoCloseable {

	private static final HttpClient HTTP = HttpClient.newHttpClient();
	static final String NONCE = "00112233445566778899aabbccddeeff";

	final BlockingQueue<JsonObject> messages = new LinkedBlockingQueue<>();
	final CompletableFuture<Integer> closeCode = new CompletableFuture<>();
	final String name;
	final UUID uuid;
	final WebSocket socket;
	private final StringBuilder text = new StringBuilder();

	TestClient(int port, String name) {
		this.name   = name;
		this.uuid   = UUID.nameUUIDFromBytes(name.getBytes());
		this.socket = HTTP.newWebSocketBuilder().buildAsync(URI.create("ws://127.0.0.1:" + port), this).join();
	}

	static TestClient loggedIn(int port, String name, String password) throws InterruptedException {
		TestClient client = new TestClient(port, name);
		client.login(password);
		client.expect("welcome");
		return client;
	}

	/** @return nonce of the gateway */
	String login(String password) throws InterruptedException {
		String serverNonce = this.expect("challenge").get("nonce").getAsString();
		this.send("""
				{"type":"login","protocol":1,"mod":"1.3.3","name":"%s","uuid":"%s","nonce":"%s","proof":"%s"}"""
				.formatted(this.name, this.uuid, NONCE, LoginProof.passwordProof(password, serverNonce, NONCE, this.name)));
		return serverNonce;
	}

	void pat(UUID entity) {
		this.send("""
				{"type":"pat","entity":{"uuid":"%s","id":42,"type":"minecraft:wolf"},"selfId":7}""".formatted(entity));
	}

	void send(String message) {
		this.socket.sendText(message, true).join();
	}

	/** Waits for the next message of the type and skips others. */
	JsonObject expect(String type) throws InterruptedException {
		while (true) {
			JsonObject message = this.messages.poll(5, TimeUnit.SECONDS);
			if (message == null) {
				throw new AssertionError(this.name + " didn't receive " + type);
			}
			if (message.get("type").getAsString().equals(type)) {
				return message;
			}
		}
	}

	int expectClose() throws Exception {
		return this.closeCode.get(5, TimeUnit.SECONDS);
	}

	/** Pats a marker entity and checks that the receiver gets no other pat before. */
	void assertNothingRelayedBeforeMarker(TestClient receiver, TestClient markerSender) throws InterruptedException {
		UUID marker = UUID.randomUUID();
		markerSender.pat(marker);
		String received = receiver.expect("pat").getAsJsonObject("entity").get("uuid").getAsString();
		if (!received.equals(marker.toString())) {
			throw new AssertionError("Unexpected pat was relayed");
		}
	}

	@Override
	public CompletionStage<?> onText(WebSocket webSocket, CharSequence data, boolean last) {
		this.text.append(data);
		if (last) {
			this.messages.add(JsonParser.parseString(this.text.toString()).getAsJsonObject());
			this.text.setLength(0);
		}
		webSocket.request(1);
		return null;
	}

	@Override
	public CompletionStage<?> onClose(WebSocket webSocket, int statusCode, String reason) {
		this.closeCode.complete(statusCode);
		return null;
	}

	@Override
	public void onError(WebSocket webSocket, Throwable error) {
		this.closeCode.completeExceptionally(error);
	}

	@Override
	public void close() {
		this.socket.abort();
	}
}
