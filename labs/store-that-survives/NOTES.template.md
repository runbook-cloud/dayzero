# Lab 17 Notes: Build a Crash-Safe Key-Value Store with a WAL and Snapshots

## Context

- Goal: build `wren-kv`, a crash-safe pure-Go key-value store backed by a CRC32-framed fsynced write-ahead log (`wal.log`) and atomic snapshotting + WAL compaction (`snapshot.json`).
- Durability and crash-recovery guarantees:

## Decision

- Binary WAL record framing (`crc32 | op | keyLen | valLen | key | val`) and torn-tail truncation rules:
- Atomic snapshot write sequence (`write tmp -> fsync tmp -> rename -> fsync dir -> truncate WAL`):

## Options rejected

- Rewriting the full JSON database file on every `PUT`/`DELETE` without a WAL:
- Skipping `fsync` or CRC32 checksums on WAL records:

## Failure modes

- Break It #1 (`SIGKILL` immediately after `PUT` and verifying recovery from `wal.log`):
- Break It #2 (appending corrupt bytes to `wal.log` and verifying torn-tail truncation preserves all prior committed keys):

## What I would change at 10x scale

- Scaling beyond a single node and RAM-resident map (group-commit batching for WAL `fsync` throughput, LSM-tree / SSTables with background compaction for datasets larger than RAM, Raft consensus replication across 3+ nodes, and checksummed snapshots streamed to object storage):
