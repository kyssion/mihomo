# Restls duplex logging fix

Production sources from github.com/metacubex/restls-client-go v0.1.9
(6566c5f8a24420fbaeb27bc74deea2597a30f4a7), including internal/helper and
quicvarint. Upstream tests, examples, fixtures and generators are omitted.
Both upstream licenses are included.

The only source changes are four debug statements in conn.go. Each direction
may log only the counter protected by its own lock. Even disabled logging
evaluates arguments. Reading the opposite direction's counter races with
full-duplex traffic. No record processing or wire format has changed.

When updating, check the upstream fix and run the inbound Restls tests under
the race detector before removing the version-specific replacements in both
go.mod files and this directory.
