package net.lopymine.patpat.gateway.config;

/** Who is allowed to pat, same meaning as in the PatPat plugin. */
public enum ListMode {
	/** Everybody can pat. */
	DISABLED,
	/** Only listed players can pat. */
	WHITELIST,
	/** Everybody except listed players can pat. */
	BLACKLIST
}
