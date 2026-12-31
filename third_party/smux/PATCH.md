# smux queued write ownership

Production files and license from github.com/metacubex/smux v0.0.0-20260105030934-d0c8756d3141.
In session.go a write enqueues its own pooled payload, which the sender
recycles after I/O. Previously a deadline, shutdown or socket error could
return control to the writer while the sender still used its buffer.
Unsent frames can be garbage collected on shutdown. Framing is unchanged.

Recheck upstream ownership semantics and repeat the inbound race tests
before removing this version-specific replacement from both Go modules.
