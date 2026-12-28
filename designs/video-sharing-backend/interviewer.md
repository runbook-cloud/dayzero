# Interviewer Guide: A Video-Sharing Backend

Spoiler file for `tools/practice`. Do not read directly before completing the drill.

<!-- dayzero:facts -->
### topic: scale-and-traffic | aliases: scale, traffic, users, views, uploads, dau, qps, bandwidth, volume, how many
Ledger expects 2 million daily active viewers (watching an average of 3 videos per day = 6 million video views/day, ~70 starts/sec average, peaking at 800 starts/sec during partner launches) and 20,000 new video uploads per day (average 5 minutes long, 250 MB raw upload; max 2 hours / 10 GB per file). Read-to-write ratio is roughly 300:1. Peak concurrent viewers hit 150,000 simultaneously during major merchant announcements.

### topic: video-formats-and-playback | aliases: format, codecs, hls, dash, adaptive, bitrate, streaming, playback, resolutions, transcoding
Videos must play smoothly across desktop browsers, iOS, and Android using adaptive bitrate streaming (HLS/CMAF or DASH) with 4-second to 6-second segments. Standard output ladder is 360p (800 kbps), 720p (2.5 Mbps), and 1080p (5 Mbps) in H.264/AAC (plus optional AV1/VP9 for top-viewed videos to cut egress cost). Average blended streaming bitrate across viewers is ~2.5 Mbps.

### topic: latency-and-slo | aliases: latency, slo, sla, startup, buffering, rebuffer, publish, processing time, availability
Playback availability SLO is 99.95%. Time-to-first-frame (TTFF) target is p95 <= 1.5 seconds globally, with rebuffer ratio under 0.5%. Upload-to-playable latency target: a 5-minute video should be playable at 360p/720p within 2 minutes of upload completion (and full 1080p ladder within 5 minutes). View counts and analytics may be eventually consistent (up to 60 seconds lag).

### topic: uploads-and-reliability | aliases: upload, resumable, multipart, chunk, client, network, mobile, timeout, size, direct
Creators upload over unreliable office and mobile Wi-Fi. Uploads up to 10 GB must be resumable (multipart/chunked direct-to-object-storage using pre-signed URLs so `phoenix-media` API servers never proxy multi-gigabyte streams). Duplicate upload completion callbacks must be idempotent so a video is never transcoded twice.

### topic: storage-and-retention | aliases: storage, object storage, s3, size, retention, raw, lifecycle, cost, disk, metadata
20,000 uploads/day x 250 MB raw = ~5 TB/day of raw source files. The transcoded multi-bitrate ladder + thumbnails adds roughly 1.5x to 2x (~8 to 10 TB/day of encoded segments), totaling ~13 to 15 TB/day (~5 PB/year). Raw source uploads move to infrequent/cold archive after 30 days (kept for future re-encoding). Encoded segments stay in standard object storage; cold long-tail videos with zero views in 180 days can transition to cheaper tiers or keep only 720p/360p cached.

### topic: cdn-and-caching | aliases: cdn, edge, cache, egress, bandwidth, hot, viral, long tail, origin shield
View distribution follows a steep Zipf curve: the top 2% of videos generate 75% of all views. At 150,000 peak concurrent viewers x 2.5 Mbps, peak global egress is **~375 Gbps**. Serving that from origin object storage would be slow and prohibitively expensive; a multi-tier CDN with origin shield (or `wren-proxy` edge caches) is mandatory, targeting >= 95% cache hit ratio on segments.

### topic: metadata-and-search | aliases: metadata, database, postgres, catalog, search, views, counters, comments, state
Each video has metadata (title, owner, tenant, visibility ACL, processing status, manifest URL, duration, tags) totaling ~2 KB/row (~7.3M videos/year = ~15 GB/year -- small enough for a sharded or read-replicated relational DB). Metadata read QPS peaks at ~5,000 QPS (heavily cacheable in Redis). View counters and watch-progress heartbeats (every 30 seconds from 150,000 viewers = 5,000 writes/sec) must not hammer the primary metadata database row directly.

### topic: transcoding-pipeline | aliases: transcode, workers, dag, ffmpeg, gpu, cpu, split, parallel, queue, chunking
Transcoding a 2-hour 1080p video sequentially on one CPU takes 40 to 90 minutes, blowing the publish latency target. Splitting long videos into GOP-aligned chunks (e.g., 1 to 2 minute chunks) allows parallel transcoding across stateless worker nodes (spot/preemptible CPU or GPU workers) before stitching the HLS/DASH manifest. Workers must validate container headers and sanitize inputs in sandboxed containers to prevent FFmpeg parser exploits.

### topic: security-and-access-control | aliases: security, auth, access, private, public, signed url, drm, moderation, virus, permissions
Roughly 60% of videos are public merchant docs; 40% are private/internal or tenant-restricted (compliance trainings, partner briefings). Private videos must never be publicly guessable on CDN URLs: use short-lived signed CDN URLs or signed cookies (15 to 60 minute TTL) validated at the edge after `phoenix-media` checks RBAC. Uploaded files must pass malware/codec validation and content-policy checks before moving from `QUARANTINED` to `PUBLISHED`.

### topic: team-and-cost | aliases: cost, budget, team, operations, spot, egress, optimization
A 10-engineer media platform team operates `phoenix-media`. CDN egress and transcoding compute are the two largest monthly expenses; using spot/preemptible workers for transcoding (with checkpointed chunk retries) and lazy/on-demand encoding of rarely used renditions (such as AV1 or 4K) are strong cost levers.
<!-- /dayzero:facts -->

<!-- dayzero:change -->
## 20-Minute Requirement Change

Ledger announces a major global product keynote video (15 minutes, 1080p) and simultaneously rolls out **private merchant-only compliance briefings**:
1. **Viral thundering herd:** At 10:00 UTC, **1.2 million viewers** click play on the same newly published keynote within 60 seconds (8x normal peak concurrent viewers = **~3 Tbps** peak egress), while the CDN cache is completely cold for the video's segments.
2. **Instant revocation for private videos:** A merchant accidentally uploads a private video containing sensitive fee schedules and clicks "Unpublish / Delete" 10 minutes after sharing the link. Legal requires that playback stops globally within **30 seconds**, even for viewers who already hold a valid 60-minute signed URL.

Adapt your design for the remaining 25 minutes:
- How do you survive 1.2 million viewers hitting a cold video within 60 seconds without melting your origin object storage or triggering a cache-stampede failure?
- How do you guarantee a revoked private video stops playing globally within 30 seconds without destroying your 95% CDN cache hit ratio or calling the origin database on every 4-second video segment?
- How do you handle the 40,000 view-count and progress heartbeats per second from 1.2M viewers without taking down your metadata database?
<!-- /dayzero:change -->

<!-- dayzero:scoring -->
## Scoring Guide

### Area 1: Requirements
- **Weak:** Designs a simple web server that uploads files through the API pod, runs FFmpeg synchronously, and serves MP4s from S3 without asking about video size, adaptive streaming, CDN egress, private ACLs, or publish latency.
- **Acceptable:** Clarifies upload volume, viewer scale, adaptive bitrate (HLS/DASH), resumable uploads, async transcoding, and CDN delivery.
- **Senior:** Quickly pins down the 300:1 read/write ratio, 375 Gbps baseline egress (making CDN + origin shield non-negotiable), 2-minute playable latency (requiring GOP-chunked parallel transcoding + progressive ladder publishing), public vs private access control, and write-heavy view/progress counters separate from the metadata DB.

### Area 2: Numbers
- **Weak:** Ignores egress bandwidth, storage growth, or chunk transcoding parallelism.
- **Acceptable:** Computes ~5 TB/day raw + ~9 TB/day encoded (~5 PB/year), 150k concurrent x 2.5 Mbps = ~375 Gbps baseline egress, and ~5,000 heartbeats/sec.
- **Senior:** Connects numbers directly to bottlenecks at both baseline and minute 20:
  - **Storage:** ~14 TB/day (~5 PB/year) -> raw archived after 30d; only popular videos get expensive AV1 encoding.
  - **Keynote burst (minute 20):** 1.2M viewers x 2.5 Mbps = **3 Tbps** (~375 GB/sec) egress! Each 4-second 1080p segment is ~2.5 MB; without **request coalescing (collapsed forwarding)** at CDN edge + Origin Shield, even 1% of 1.2M viewers missing cache on segment 1 sends 12,000 simultaneous origin fetches = 30 GB/sec from one S3 prefix!
  - **Heartbeat storm:** 1.2M viewers / 30s = **40,000 writes/sec** -> impossible to `UPDATE videos SET views = views + 1` in Postgres; requires stream ingestion (Kafka) + batched/buffered aggregation.

### Area 3: Design
- **Weak:** Proxies 10 GB uploads through app servers, transcodes whole files serially on one worker, stores everything in one Postgres + S3 setup, and uses uncached signed URLs that bypass the CDN.
- **Acceptable:** Uses direct-to-S3 multipart resumable uploads via pre-signed URLs, event-driven transcoding DAG (split -> parallel FFmpeg -> stitch manifest), object storage + CDN for HLS/DASH segments, Postgres + Redis for metadata, and async queue for view counts.
- **Senior:** Designs a clean, cost-aware, end-to-end media pipeline:
  - **Upload path:** Client -> `phoenix-media` API (creates upload session, returns multipart pre-signed URLs) -> direct chunk upload to raw object-storage bucket -> idempotent completion event -> malware/codec probe in sandboxed worker.
  - **Parallel Transcoding DAG:** Split video on GOP/keyframe boundaries into ~60s chunks -> fan out across spot/preemptible workers -> publish **360p + 720p first** (hits <2 min time-to-playable SLO) while 1080p finishes in parallel -> write immutable content-addressed CMAF segments + HLS/DASH manifests.
  - **Playback & CDN:** Immutable segments cached aggressively (long TTL, **strip auth query params from cache key** so signed URLs still hit cache!) behind CDN edge + **Origin Shield** with **request coalescing / collapsed forwarding**.
  - **Telemetry & Counters:** View starts and 30s watch heartbeats go to a lightweight ingest endpoint -> Kafka -> streaming aggregator (flushing batched deltas to Postgres/ClickHouse every 10 to 30 seconds).

### Area 4: Failure and Recovery
- **Weak:** Lets 1.2M viewers stampede origin on cold cache, ignores spot-worker preemptions mid-transcode, or checks Postgres on every segment to solve the 30-second revocation requirement.
- **Acceptable:** Mentions CDN request coalescing, spot-instance retry per chunk, and CDN purge + short-lived tokens for revocation.
- **Senior:** Solves all three minute-20 challenges cleanly:
  - **1.2M cold-cache thundering herd:** (1) Enable **collapsed forwarding / request coalescing** at every CDN PoP and Origin Shield so 100,000 simultaneous requests for `seg_0001.m4s` trigger exactly 1 origin fetch per shield; (2) for scheduled high-profile keynotes, **pre-warm** the manifest and first 3 segments into major CDN PoPs before 10:00 UTC; (3) use multi-CDN or regional origin mirrors so 3 Tbps does not exceed one CDN's PoP capacity.
  - **30-second revocation without breaking cache:** Keep heavy video segments cached at the CDN with a normalized cache key (without user tokens), and solve revocation at the edge via either: (a) **short-TTL manifests + edge revocation list** (push revoked `video_id`s via fast edge KV / gossip to all PoPs within 5 to 10 seconds; `wren-proxy`/CDN edge checks the local in-memory revocation set on every manifest/segment request in microseconds with zero origin DB calls), AND/OR (b) **envelope-encrypted HLS/DASH segments** where segments stay 100% CDN-cached while the tiny AES-128 decryption key endpoint checks revocation/ACL (key rotation/revocation stops playback immediately on the next key fetch).
  - **40k/sec heartbeat surge:** Decouple completely from Postgres via edge-batched beacons (increase heartbeat interval adaptively during spikes, e.g., 30s -> 120s) -> Kafka -> windowed aggregation, shedding progress-bar sync before playback if overloaded.

### Area 5: Trade-Offs and Communication
- **Weak:** Mixes up signed URLs with uncacheable URLs (accidentally causing 0% cache hit ratio on private videos) or ignores transcoding cost vs publish latency.
- **Acceptable:** Explains progressive publishing (low-res first), direct-to-S3 uploads, and CDN caching vs origin load.
- **Senior:** Explicitly highlights subtle media trade-offs: stripping query-string tokens from CDN cache keys after edge signature verification (so private videos still get 95%+ cache hit ratio); why GOP-chunked transcoding on spot instances beats giant stateful encoders (fast publish + 70% cheaper + trivial chunk retry); why lazy AV1 encoding only for top 2% videos saves both compute and egress; and why edge-replicated revocation sets beat origin auth callbacks on every segment.

### What Separates a Senior Answer from an Acceptable One
- **Collapsed forwarding + Origin Shield:** Acceptable answers say "use a CDN." Senior answers know a cold viral video at 1.2M viewers will still crush origin unless **request coalescing (collapsed forwarding)** and an **Origin Shield** collapse thousands of concurrent misses into one origin read.
- **Private video caching without cache fragmentation:** Senior answers explicitly separate **edge authorization** (validate signed cookie/token + local revocation list) from **CDN cache key** (`video_id/rendition/segment.m4s`) so 10,000 authorized viewers share one cached segment instead of 10,000 cache misses.
- **Sub-30s revocation at scale:** Senior answers push a tiny `revoked_video_ids` set to edge PoPs (or revoke AES segment decryption keys) rather than cutting segment TTLs to 10 seconds or hitting Postgres per segment.
- **Progressive ladder publishing + GOP chunking:** Senior answers split long videos on keyframes to parallelize transcoding and publish 360p/720p first to meet the 2-minute playable SLA.
- **Security of untrusted uploads:** Senior answers sandbox FFmpeg/transcoding workers (gVisor/Firecracker/non-root containers, no internal network access) because media parsers are a classic RCE vector.

### Five Hard Follow-Up Questions

1. **Change control:** You want to upgrade FFmpeg and change the H.264 encoding ladder (bitrates and GOP size) to reduce egress cost by 20%. How do you roll that out without breaking playback on older iOS/Android clients or corrupting new uploads?
   - *Strong answer:* Run an automated golden-video test suite checking perceptual quality (VMAF score), segment alignment, and playback across target client matrix (Safari/iOS, Android ExoPlayer, Chrome). Roll out the new transcoder worker image via canary queue (1% of uploads -> 10% -> 100%) while monitoring client-side startup failure, decoder error, and rebuffer-ratio telemetry by client OS version; keep old segment paths immutable so existing videos are unaffected.

2. **Blast radius:** A malicious or corrupted `.mp4` upload triggers an infinite loop or memory exhaustion bug in FFmpeg, crashing transcoding workers repeatedly (poison pill). How do you stop one bad upload from backing up the entire 20,000-videos/day queue?
   - *Strong answer:* Run every FFmpeg worker inside a strict sandbox (CPU, RAM, wall-clock timeout, no egress network). Track per-chunk and per-video retry counts (max 3 attempts); on repeated crash or timeout, transition the video to `FAILED_PROCESSING` in a Dead-Letter Queue, alert media ops, and isolate long/large uploads (>1 GB) onto a separate worker pool from short (<10 min) uploads so big jobs never head-of-line block quick publishes.

3. **Rollback:** A new edge-proxy config change accidentally includes the user's `sig=` query parameter in the CDN cache key, causing cache hit ratio to plummet from 96% to 5% and origin S3 egress to spike 20x. How do you detect it, stop the origin meltdown, and roll back cleanly?
   - *Strong answer:* Alert within 60 seconds on CDN cache-hit-ratio drop and origin 4xx/5xx or egress spike. Immediately roll back the versioned `wren-proxy`/CDN edge config bundle to the previous known-good release (config propagates in <30 seconds). While cache re-warms, rely on Origin Shield request coalescing and origin rate-limiting (shedding 1080p in favor of 720p/360p if origin bandwidth saturates) until edge hit ratios recover above 90%.

4. **Upload resume and orphan cleanup:** Creators abandon 15% of multipart uploads halfway through after uploading 4 GB of parts. How do you prevent petabytes of orphaned parts from silently inflating your S3 bill?
   - *Strong answer:* Configure object-storage bucket **lifecycle abort rules** for incomplete multipart uploads (for example, abort and delete uncommitted parts after 48 hours), paired with a periodic reconciler in `phoenix-media` that marks stale `UPLOADING` DB records as `EXPIRED` and deletes unreferenced raw objects.

5. **Write durability for metadata and playback state:** During a primary metadata database failover, uploads still arrive and viewers are still watching. How do you keep playback uninterrupted and avoid losing newly completed uploads?
   - *Strong answer:* Playback of already-published videos relies on cached manifests/metadata in Redis/CDN edge with stale-while-revalidate fallback, so a 30-second metadata DB failover causes zero playback interruption. For upload completions, clients retry idempotently with a `client_upload_id`, and object-storage `ObjectCreated` events sit durably in Kafka until the metadata DB primary is back online, guaranteeing zero lost uploads.

### Prove It

Build and test the core edge caching and durable storage mechanics from this design in the matching `dayzero` labs:
- **Lab 16 (`labs/edge-proxy`):** Build `wren-proxy` with rate limiting, timeouts, retries, and circuit breaking (`make start LAB=edge-proxy`).
- **Lab 17 (`labs/store-that-survives`):** Build `wren-kv`, a crash-safe key-value store with a write-ahead log and snapshots (`make start LAB=store-that-survives`).
<!-- /dayzero:scoring -->