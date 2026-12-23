package net.lopymine.patpat.gateway;

import java.io.*;
import java.nio.charset.StandardCharsets;
import java.nio.file.Path;
import java.util.Properties;
import net.lopymine.patpat.gateway.auth.MojangApi;
import net.lopymine.patpat.gateway.command.GatewayCommands;
import net.lopymine.patpat.gateway.config.GatewayConfig;

public final class GatewayMain {

	public static final String VERSION = readVersion();

	private GatewayMain() {
	}

	/** @param args optional directory for config.json and player-list.txt, the current directory by default */
	public static void main(String[] args) throws InterruptedException {
		Path directory = Path.of(args.length > 0 ? args[0] : ".").toAbsolutePath().normalize();
		Gateway gateway;
		int port;
		try {
			gateway = new Gateway(directory, new MojangApi());
			port    = gateway.start();
		} catch (IOException e) {
			GatewayLog.error(e.getMessage());
			System.exit(1);
			return;
		}

		Runtime.getRuntime().addShutdownHook(new Thread(() -> {
			try {
				gateway.close();
			} catch (InterruptedException ignored) {
				// The process ends anyway
			}
		}, "patpat-shutdown"));

		GatewayConfig config = gateway.getConfig();
		GatewayLog.info("PatPat gateway {} is listening on port {}, config: {}", VERSION, port, directory);
		GatewayLog.info("Players connect with: /patpat-client gateway set <your address>:{} {}", port, config.password);
		if (!config.onlineMode) {
			GatewayLog.warn("onlineMode is disabled, players can pretend to be somebody else!");
		}
		if (config.password.isEmpty()) {
			GatewayLog.warn("There is no password, everybody who knows the address can connect!");
		}

		readConsole(new GatewayCommands(gateway, System.out::println));
	}

	private static void readConsole(GatewayCommands commands) {
		// Ends without a console (systemd, docker without -i), the gateway keeps running then
		try (BufferedReader reader = new BufferedReader(new InputStreamReader(System.in, StandardCharsets.UTF_8))) {
			String line;
			while ((line = reader.readLine()) != null) {
				if (line.strip().equalsIgnoreCase("stop")) {
					System.exit(0);
				}
				commands.execute(line);
			}
		} catch (IOException e) {
			GatewayLog.warn("Console is unavailable: {}", e.getMessage());
		}
	}

	private static String readVersion() {
		try (InputStream stream = GatewayMain.class.getResourceAsStream("/gateway.properties")) {
			Properties properties = new Properties();
			properties.load(stream);
			return properties.getProperty("version");
		} catch (IOException e) {
			throw new UncheckedIOException(e);
		}
	}
}
