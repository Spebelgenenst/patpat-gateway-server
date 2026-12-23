package net.lopymine.patpat.gateway;

import static org.junit.jupiter.api.Assertions.*;

import java.io.IOException;
import java.nio.file.*;
import java.time.Duration;
import net.lopymine.patpat.gateway.auth.LoginProof;
import net.lopymine.patpat.gateway.config.*;
import org.junit.jupiter.api.Test;
import org.junit.jupiter.api.io.TempDir;

class ConfigTest {

	@TempDir
	private Path directory;

	@Test
	void createsConfigWithRandomPassword() throws Exception {
		GatewayConfig created = GatewayConfig.load(this.directory);
		assertEquals(16, created.password.length());
		assertTrue(created.onlineMode);

		GatewayConfig loaded = GatewayConfig.load(this.directory);
		assertEquals(created.password, loaded.password);
		assertEquals("1sec", loaded.rateLimit.tokenInterval.toString());
	}

	@Test
	void usesDefaultsForMissingOptions() throws Exception {
		Files.writeString(this.directory.resolve("config.json"), "{\"port\": 1234}");
		GatewayConfig config = GatewayConfig.load(this.directory);
		assertEquals(1234, config.port);
		assertEquals(ListMode.DISABLED, config.listMode);
	}

	@Test
	void rejectsInvalidConfigs() throws Exception {
		for (String json : new String[]{"", "{", "{\"port\": 70000}", "{\"listMode\": \"NOPE\"}", "{\"rateLimit\": {\"tokenInterval\": \"5 bananas\"}}", "{\"rateLimit\": {\"tokenLimit\": 0}}"}) {
			Files.writeString(this.directory.resolve("config.json"), json);
			assertThrows(IOException.class, () -> GatewayConfig.load(this.directory), json);
		}
	}

	@Test
	void parsesTime() {
		assertEquals(Duration.ofSeconds(15), Time.of("15").toDuration());
		assertEquals(Duration.ofMinutes(20), Time.of("20m").toDuration());
		assertEquals(Duration.ofDays(2), Time.of("2days").toDuration());
		assertThrows(IllegalArgumentException.class, () -> Time.of("abc"));
	}

	/** The mod has a test with the same values, both sides must calculate the same hashes. */
	@Test
	void calculatesKnownHashes() {
		String serverNonce = "0123456789abcdef0123456789abcdef";
		String clientNonce = "fedcba9876543210fedcba9876543210";
		assertEquals("4d73c888f90e50f21e27b7f4c98b8b85baf29fa5", LoginProof.mojangServerId(serverNonce, clientNonce));
		assertEquals("62eac4b770a537bd292db8c2776bafd9e94ee5129965db386a27b789ca7eb297", LoginProof.passwordProof("pässword", serverNonce, clientNonce, "Alice"));
	}
}
