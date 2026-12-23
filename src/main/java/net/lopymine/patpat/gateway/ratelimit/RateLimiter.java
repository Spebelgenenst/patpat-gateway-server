package net.lopymine.patpat.gateway.ratelimit;

import java.util.*;
import java.util.concurrent.*;
import net.lopymine.patpat.gateway.config.GatewayConfig.RateLimit;

/**
 * Token bucket for each player, same behavior as in the PatPat plugin:
 * a pat costs one token and {@code tokenIncrement} tokens are given back every {@code tokenInterval}.
 */
public class RateLimiter implements AutoCloseable {

	private final Map<UUID, Integer> tokens = new ConcurrentHashMap<>();
	private final ScheduledExecutorService executor = Executors.newSingleThreadScheduledExecutor(
			Thread.ofPlatform().name("patpat-ratelimit").daemon().factory()
	);
	private volatile RateLimit config;
	private ScheduledFuture<?> task;

	public RateLimiter(RateLimit config) {
		this.reload(config);
	}

	public synchronized void reload(RateLimit config) {
		this.config = config;
		if (this.task != null) {
			this.task.cancel(false);
			this.task = null;
		}
		if (!config.enabled) {
			this.tokens.clear();
			return;
		}
		long period = config.tokenInterval.toDuration().toSeconds();
		this.task = this.executor.scheduleAtFixedRate(this::addTokens, period, period, TimeUnit.SECONDS);
	}

	/** Takes one token of the player, returns false if there are none left. */
	public boolean tryPat(UUID player) {
		RateLimit limit = this.config;
		if (!limit.enabled) {
			return true;
		}
		boolean[] allowed = new boolean[1];
		this.tokens.compute(player, (uuid, value) -> {
			int available = value == null ? limit.tokenLimit : Math.min(value, limit.tokenLimit);
			allowed[0] = available > 0;
			return allowed[0] ? available - 1 : available;
		});
		return allowed[0];
	}

	public int getAvailablePats(UUID player) {
		RateLimit limit = this.config;
		return Math.min(this.tokens.getOrDefault(player, limit.tokenLimit), limit.tokenLimit);
	}

	void addTokens() {
		RateLimit limit = this.config;
		for (UUID player : this.tokens.keySet()) {
			// Full buckets are removed, so the map contains only players who recently patted someone
			this.tokens.computeIfPresent(player, (uuid, value) -> {
				long increased = (long) value + limit.tokenIncrement;
				return increased >= limit.tokenLimit ? null : (int) increased;
			});
		}
	}

	@Override
	public void close() {
		this.executor.shutdownNow();
	}
}
