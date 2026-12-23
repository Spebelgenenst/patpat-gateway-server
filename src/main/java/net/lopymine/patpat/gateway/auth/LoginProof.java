package net.lopymine.patpat.gateway.auth;

import java.nio.charset.StandardCharsets;
import java.security.*;
import java.util.HexFormat;
import javax.crypto.Mac;
import javax.crypto.spec.SecretKeySpec;

/** Hashes used during login. The mod contains the same code, see PROTOCOL.md. */
public final class LoginProof {

	private static final SecureRandom RANDOM = new SecureRandom();

	private LoginProof() {
	}

	public static String randomNonce() {
		byte[] bytes = new byte[16];
		RANDOM.nextBytes(bytes);
		return HexFormat.of().formatHex(bytes);
	}

	/**
	 * Server id for the Mojang session check. Both sides contribute randomness and the result is a hash, so a
	 * malicious gateway can't choose a value that would let it log in to another Minecraft server as the player.
	 */
	public static String mojangServerId(String serverNonce, String clientNonce) {
		try {
			MessageDigest digest = MessageDigest.getInstance("SHA-1");
			byte[] hash = digest.digest(("patpat-gateway:" + serverNonce + ":" + clientNonce).getBytes(StandardCharsets.UTF_8));
			return HexFormat.of().formatHex(hash);
		} catch (GeneralSecurityException e) {
			throw new IllegalStateException(e);
		}
	}

	/** Proves knowledge of the password without sending it. */
	public static String passwordProof(String password, String serverNonce, String clientNonce, String playerName) {
		try {
			Mac mac = Mac.getInstance("HmacSHA256");
			mac.init(new SecretKeySpec(password.getBytes(StandardCharsets.UTF_8), "HmacSHA256"));
			byte[] hash = mac.doFinal((serverNonce + ":" + clientNonce + ":" + playerName).getBytes(StandardCharsets.UTF_8));
			return HexFormat.of().formatHex(hash);
		} catch (GeneralSecurityException e) {
			throw new IllegalStateException(e);
		}
	}

	public static boolean matches(String expected, String actual) {
		return MessageDigest.isEqual(expected.getBytes(StandardCharsets.UTF_8), actual.getBytes(StandardCharsets.UTF_8));
	}
}
