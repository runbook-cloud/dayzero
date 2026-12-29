# Lab 17 Reference Explanations: Build a Crash-Safe Key-Value Store with a WAL and Snapshots

Do not read this file until you have completed the lab and recorded your own answers in `work/store-that-survives/NOTES.md`.

## Key Design Notes

- **Why append-only WAL + `fsync` before acknowledging:**
  Appending a fixed-header binary record and calling `fsync` (`wal.Sync()`) before returning `200 OK` guarantees that every acknowledged write survives a `SIGKILL` or power loss without rewriting the entire dataset on every mutation.
- **Why CRC32 framing + torn-tail truncation:**
  If a crash occurs mid-write, the tail of `wal.log` may contain partial header bytes, truncated payload bytes, or corrupted data. Computing IEEE CRC32 over `[op | keyLen | valLen | key | val]` lets recovery detect any torn or corrupt tail, truncate `wal.log` back to the last valid offset, and preserve every previously committed record.
- **Why atomic `write tmp -> fsync -> rename -> fsync dir -> truncate WAL`:**
  Writing directly over `snapshot.json` risks leaving a half-written file if the process dies mid-snapshot. Writing to `snapshot.json.tmp`, calling `Sync()`, atomically renaming over `snapshot.json`, syncing the parent directory, and only THEN truncating `wal.log` guarantees there is never a window where both the old snapshot and the WAL are lost.
