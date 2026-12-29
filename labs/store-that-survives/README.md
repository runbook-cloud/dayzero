# Lab 17: Build a Crash-Safe Key-Value Store with a WAL and Snapshots (`store-that-survives`)

## Situation

Ledger's `wren-kv` metadata store holds feature flags and cluster lease state on local disk. An earlier prototype stored everything in memory and flushed JSON on shutdown, losing data on `SIGKILL` and corrupting the file on mid-write crashes.

Your task is to build `wren-kv` in pure Go (`work/store-that-survives/`) backed by a CRC32-framed, `fsync`ed binary write-ahead log (`wal.log`), torn-tail crash recovery, atomic snapshotting with WAL compaction (`snapshot.json`), concurrent client safety under `-race`, and clean `SIGINT`/`SIGTERM` shutdown.

**Environment:**
- `make up LAB=store-that-survives` prepares `.state/store-that-survives/data/` (pure Go stdlib, zero containers or VMs required).
- **Measured memory:** `~27 MiB` peak memory footprint (`~196 MiB` peak RSS during `go test -race ./...`), measured via `/usr/bin/time -l` on Apple Silicon macOS (pure Go stdlib, zero containers or VMs; fits well within the 1 GiB budget).

## Build

Implement `wren-kv` in `work/store-that-survives/` (`main.go` and unit tests) supporting:

1. **CLI flags:**
   - `--addr` (default `127.0.0.1:8080`), `--data-dir` (required directory storing `wal.log` and `snapshot.json`).
2. **Storage engine (`wal.log` + `snapshot.json`):**
   - Binary WAL framing: `crc32 (4B BE) | op (1B: 1=Put, 2=Delete) | keyLen (4B BE) | valLen (4B BE) | key | val`.
   - Every `Put` and `Delete` appends to `wal.log` and calls `fsync` before returning `200 OK`.
   - Startup loads `snapshot.json` (if present), replays `wal.log`, and truncates any torn or CRC32-invalid trailing bytes cleanly to the last valid offset (`torn_tail_truncated: true`) without losing prior committed records.
   - `POST /snapshot` writes `snapshot.json.tmp`, `fsync`s it, atomically `os.Rename`s it to `snapshot.json`, `fsync`s the data directory, and truncates `wal.log` to `0` bytes.
3. **HTTP API:**
   - `GET /healthz`: `200 OK` (`ok\n`).
   - `PUT /kv/{key}`, `GET /kv/{key}` (`404` when absent), `DELETE /kv/{key}`.
   - `POST /snapshot`: returns `{"keys": <n>, "wal_bytes": 0}`.
   - `GET /stats`: returns `{"keys": <n>, "wal_bytes": <bytes>, "torn_tail_truncated": <bool>}`.
   - Clean `SIGINT`/`SIGTERM` shutdown (`srv.Shutdown`, `wal.Sync`, `wal.Close`, exit `0`).

## Acceptance Criteria

Running `make check LAB=store-that-survives` executes `labs/store-that-survives/acceptance/` and verifies:

1. `Test01_BuildAndRaceUnitTests`: `go build -race` and `go test -race ./...` pass in `work/store-that-survives/`.
2. `Test02_DurabilityAcrossSIGKILL`: `PUT` and `DELETE` mutations survive a hard `SIGKILL` crash and restart.
3. `Test03_CRC32TornTailRecovery`: appending 11 corrupt bytes to `wal.log` is truncated cleanly on restart, preserving all prior committed keys and allowing new writes.
4. `Test04_AtomicSnapshotAndWALCompaction`: `POST /snapshot` writes `snapshot.json`, shrinks `wal.log` to `0` bytes, and all 20 keys survive a subsequent `SIGKILL` + restart.
5. `Test05_ConcurrentClientsAndGracefulShutdown`: 10 concurrent clients run race-free and `SIGTERM` exits `0` cleanly.

## Milestones

### Milestone 1: Binary WAL, Fsync, and Torn-Tail Recovery (150-240 min)
- Run `make up LAB=store-that-survives`, implement CRC32-framed WAL append/fsync and crash replay with torn-tail truncation in `work/store-that-survives/main.go`.

### Milestone 2: Atomic Snapshotting, Compaction, and Concurrency (150-240 min)
- Implement atomic `POST /snapshot` + WAL truncation, thread-safe HTTP handlers, unit tests (`go test -race ./...`), and graceful `SIGTERM` shutdown.
- Verify the full suite with `make check LAB=store-that-survives`.

## Break It

After all acceptance tests pass, run these two scenarios against `wren-kv` and record what you observe in `work/store-that-survives/NOTES.md`:

1. **`SIGKILL` durability test:**
   Start `wren-kv --data-dir .state/store-that-survives/data`, write a key via `curl -X PUT -d 'hello' http://127.0.0.1:8080/kv/test`, send `kill -9 <pid>`, restart `wren-kv`, and confirm `curl http://127.0.0.1:8080/kv/test` returns `hello`.
2. **Corrupt tail injection:**
   Stop `wren-kv`, append garbage bytes with `printf '\xde\xad\xbe\xef\x01' >> .state/store-that-survives/data/wal.log`, restart `wren-kv`, and inspect `GET /stats` to confirm `torn_tail_truncated: true` while `test` is still intact.

## Explain It

Record concise written answers in `work/store-that-survives/NOTES.md` and practice explaining them aloud:

### Senior Engineering Questions
1. **Why `fsync` both the temp file AND the parent directory during snapshot?** What can go wrong on ext4/XFS/APFS if you skip syncing the directory after `os.Rename`?
2. **Torn tail vs middle corruption:** Why is truncating a corrupt record at the *tail* of the WAL safe for crash recovery, while silently truncating corruption in the *middle* of the WAL would cause silent data loss?
3. **Order of operations in `POST /snapshot`:** What happens if you truncate `wal.log` *before* renaming `snapshot.json.tmp` and the process crashes between the two calls?
4. **Throughput bottleneck:** Calling `fsync` on every individual `PUT` caps throughput to disk IOPS. How does group-commit batching raise throughput without weakening durability?
5. **What breaks at 10x scale?** When the dataset exceeds RAM or needs multi-node HA, how do LSM-trees (SSTables + compaction) and Raft consensus extend this WAL + snapshot foundation?
