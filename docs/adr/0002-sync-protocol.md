# ADR 0002: Sync protocol

Status: accepted (design) · 2026-11-05. The client side is Go, not Rust: see ADR 0033

## Context

Most sync failures in existing products come from the state model, not from the transfer
protocol: a rename is treated as a delete plus a create, clients compare paths and ETags, every
platform has its own implementation, and nothing guards against a client wiping the server.

## Decision

1. **Stable identity.** Every node has a ULID `id` that never changes on rename or move, a `rev`
   that increases on every change, and a BLAKE3 `content_hash` for files.
2. **Change journal.** Every change appends a row to `change_log` (`seq`, `owner_id`, `node_id`,
   `op`, `rev`). A client stores the last `seq` it has seen. `GET /api/v1/changes?cursor=N` returns
   what changed since then (like Dropbox's list_folder/continue). A WebSocket or SSE channel only
   signals "the cursor moved", so idle clients use almost no battery.
3. **Optimistic concurrency.** Writes carry the revision they were based on (`If-Match: <rev>`).
   On a mismatch the server rejects the write. The client keeps both versions as
   `name (conflict — <device>, <date>)` and shows a resolution screen. Conflicts are deterministic
   and never silent.
4. **Transfers.** Uploads are resumable (tus). Content-defined chunking (FastCDC) with hashes
   avoids resending data the server already has. Partial delta upload of large files comes later.
5. **Safety rails.**
   - Deletes become trash entries. A client never deletes a local file unless the server
     confirms the delete.
   - If one sync pass would delete more than a threshold of a user's files, the client pauses
     and asks.
   - The server keeps previous versions (`node_versions`).
6. **Testing.** The Rust core ships a deterministic simulator: several clients and a server make
   random operations over a network that drops, reorders and delays messages, with clock skew.
   Invariants: all replicas converge, and no content that was ever acknowledged is lost
   without a trash or version entry. CI runs thousands of seeds per pull request.

## Consequences

- The server must write the journal entry in the same transaction as the change.
- Shared folders need a cursor that also covers nodes owned by other users. This is designed in
  phase 2 (likely one journal per "space").
