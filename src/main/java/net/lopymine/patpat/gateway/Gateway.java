package net.lopymine.patpat.gateway;

import java.io.IOException;
import java.nio.file.Path;
import java.util.concurrent.*;
import net.lopymine.patpat.gateway.auth.MojangApi;
import net.lopymine.patpat.gateway.config.*;
import net.lopymine.patpat.gateway.net.GatewayServer;
import net.lopymine.patpat.gateway.ratelimit.RateLimiter;

/** Everything that belongs to one running gateway. */
public class Gateway implements AutoCloseable {

	private final Path directory;
	private final MojangApi mojang;
	private final PlayerList playerList;
	private final RateLimiter rateLimiter;
	private final GatewayServer server;
	private GatewayConfig config;

	public Gateway(Path directory, MojangApi mojang) throws IOException {
		this.directory   = directory;
		this.mojang      = mojang;
		this.config      = GatewayConfig.load(directory);
		this.playerList  = new PlayerList(directory);
		this.playerList.reload();
		this.rateLimiter = new RateLimiter(this.config.rateLimit);
		this.server      = new GatewayServer(this.config, this.playerList, this.rateLimiter, mojang);
		GatewayLog.setDebugEnabled(this.config.debug);
	}

	/** @return the port on which the gateway listens */
	public int start() throws IOException, InterruptedException {
		this.server.start();
		try {
			return this.server.getStarted().get();
		} catch (ExecutionException e) {
			throw new IOException("Failed to listen on %s:%d: %s".formatted(this.config.host, this.config.port, e.getCause().getMessage()), e.getCause());
		}
	}

	/** Applies changes of the config files, only host and port need a restart. */
	public void reload() throws IOException {
		GatewayConfig loaded = GatewayConfig.load(this.directory);
		this.playerList.reload();
		this.config = loaded;
		this.applyConfig();
	}

	public void saveConfig() throws IOException {
		this.config.save(this.directory);
		this.applyConfig();
	}

	private void applyConfig() {
		GatewayLog.setDebugEnabled(this.config.debug);
		this.server.setConfig(this.config);
		this.rateLimiter.reload(this.config.rateLimit);
	}

	public GatewayConfig getConfig() {
		return this.config;
	}

	public PlayerList getPlayerList() {
		return this.playerList;
	}

	public RateLimiter getRateLimiter() {
		return this.rateLimiter;
	}

	public GatewayServer getServer() {
		return this.server;
	}

	public MojangApi getMojang() {
		return this.mojang;
	}

	@Override
	public void close() throws InterruptedException {
		this.server.stop(1000, "Gateway is shutting down");
		this.rateLimiter.close();
	}
}
