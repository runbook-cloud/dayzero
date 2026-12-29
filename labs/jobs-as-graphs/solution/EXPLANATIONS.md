# Lab 21 Reference Explanations: Build Event-Driven DAG Pipelines with Argo Workflows and Events (CAPA)

Do not read this file until you have completed the Predict, Try, Explain exercises in `README.md` and recorded your own answers in `work/jobs-as-graphs/NOTES.md`.

## Predict, Try, Explain Reference Notes

### 1. DAG `dependencies`, `withParam` fan-out, and output parameter aggregation (`capa/workflows/dag`, `capa/workflows/templates`, `capa/workflows/data-processing-jobs`)

- **How `withParam` dynamically expands DAG tasks:**
  `fanout-shards` writes a JSON array (`["us-east","eu-west","ap-south"]`) to `/tmp/shards.json` and exposes it as output parameter `shards`. Because `process-shard` declares `dependencies: [fanout-shards]` and `withParam: "{{tasks.fanout-shards.outputs.parameters.shards}}"`, Argo Workflows spawns three parallel pods concurrently (one per shard). Downstream, `aggregate` (`dependencies: [process-shard]`) waits until all three parallel tasks succeed and receives their combined outputs via `{{tasks.process-shard.outputs.parameters.result}}`.
- **Why `WorkflowTaskResult` RBAC is required:**
  In Argo Workflows v3.4+ and v4.x, the `argoexec` executor container writes task output parameters back to the Kubernetes API via `WorkflowTaskResult` CRs rather than patching the `Workflow` object directly, so `serviceAccountName: phoenix-workflow-sa` needs `create`/`patch` permissions on `workflowtaskresults`.
- **Official references:**
  - Argo Workflows DAGs & Templates: https://argo-workflows.readthedocs.io/en/release-4.1/

### 2. Event-driven pipelines (`EventSource` -> `EventBus` -> `Sensor` -> `Workflow`) (`capa/events/fundamentals`, `capa/events/components-and-architecture`)

- **Why Argo Events decouples `EventSource` and `Sensor` via `EventBus` (JetStream):**
  `EventSource` ingests external signals (HTTP webhooks, Kafka, S3, GitHub) and publishes durable messages onto the JetStream `EventBus`. `Sensor` subscribes to one or more dependencies, filters/transforms payloads, extracts fields (`dataKey: body.batch_id`), and injects them into trigger templates (`dest: spec.arguments.parameters.0.value`). Decoupling via `EventBus` absorbs webhook bursts and allows multiple independent Sensors to react to the same event stream.
- **Official references:**
  - Argo Events Architecture: https://argoproj.github.io/argo-events/
