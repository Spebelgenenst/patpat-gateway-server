package net.lopymine.patpat.gateway.net;

import java.util.UUID;

/**
 * Identifies the patted entity.
 *
 * @param uuid UUID of the entity
 * @param id   network id of the entity, fallback for servers which show different UUIDs to each player, -1 if unknown
 * @param type entity type, e.g. "minecraft:wolf"
 */
public record PattedEntity(UUID uuid, int id, String type) {
}
