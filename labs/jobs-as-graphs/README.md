# Lab 21: Build Event-Driven DAG Pipelines with Argo Workflows and Events (CAPA) (`jobs-as-graphs`)

## Situation

Ledger runs multi-region payment settlement batches across three shards (`us-east`, `eu-west`, `ap-south`) whenever an upstream settlement webhook arrives. Running sequential scripts is too slow, and manual job submission does not scale.

Your task is to author an Argo Workflows (`v4.1.8`) `WorkflowTemplate` DAG with `withParam` parallel fan-out, `retryStrategy`, and output parameter aggregation, wired to an Argo Events (`v1.9.14`) JetStream `EventBus`, webhook `EventSource`, and `Sensor` that injects the incoming `batch_id` payload directly into each triggered `Workflow`.

**Environment:**
- `make up LAB=jobs-as-graphs` provisions a single-node `kind` cluster (`Kubernetes v1.37.0`) running Argo Workflows `v4.1.8` (`server.enabled=false`) and Argo Events `v1.9.14`, plus namespace `phoenix` and `ServiceAccount/phoenix-workflow-sa` with `WorkflowTaskResult` and `Workflow` RBAC. All images are pinned to verified multi-arch digests and `~/.kube/config` is untouched.
- **Measured memory:** `~1.36 GiB` peak (`1.176 GiB` baseline after provisioning Argo Workflows and Argo Events, `1.355 GiB` after JetStream `EventBus`, `EventSource`, `Sensor`, and parallel DAG execution), measured via `docker stats --no-stream --format '{{.Name}} {{.MemUsage}}'` on the `kind` control-plane container on Apple Silicon macOS with Colima (fits comfortably within the 3 GiB budget).

## Build

Author two manifest files under `work/jobs-as-graphs/manifests/` and apply them with `work/jobs-as-graphs/apply.sh`:

1. **`manifests/workflow-template.yaml` (`WorkflowTemplate/phoenix-settlement-dag` in `phoenix`):**
   - Input parameter `batch_id` (default `"batch-001"`), `serviceAccountName: phoenix-workflow-sa`.
   - DAG tasks:
     - `fanout-shards`: emits JSON array `["us-east","eu-west","ap-south"]` as output parameter `shards`.
     - `process-shard` (`dependencies: [fanout-shards]`, `withParam: "{{tasks.fanout-shards.outputs.parameters.shards}}"`, `retryStrategy.limit: 2`): emits `<batch_id>:<shard>:ok` as output parameter `result`.
     - `aggregate` (`dependencies: [process-shard]`): emits `batch=<batch_id> results=<...>` as output parameter `summary`.
2. **`manifests/events-pipeline.yaml` (in `phoenix`):**
   - `EventBus/default` using `spec.jetstream` (`replicas: 1` with `streamConfig` `replicas: 1` so single-node JetStream creates streams cleanly).
   - `EventSource/phoenix-webhook` exposing `POST /settlement` on port `12000`.
   - `Sensor/phoenix-settlement-sensor` (`serviceAccountName: phoenix-workflow-sa`) listening on `phoenix-webhook/settlement` and triggering a `Workflow` (`generateName: settlement-evt-`) referencing `WorkflowTemplate/phoenix-settlement-dag` with `body.batch_id` injected into `spec.arguments.parameters.0.value`.

## Acceptance Criteria

Running `make check LAB=jobs-as-graphs` executes `labs/jobs-as-graphs/acceptance/` and verifies:

1. `Test01_WorkflowTemplateDAGFanOutAndAggregation`: submitting a `Workflow` referencing `phoenix-settlement-dag` (`batch_id=direct-42`) succeeds with all 3 parallel `withParam` shards (`direct-42:us-east:ok`, `eu-west`, `ap-south`) aggregated into `batch=direct-42`.
2. `Test02_ArgoEventsWebhookTriggersWorkflow`: posting `{"batch_id":"event-99"}` to `phoenix-webhook-eventsource-svc:12000/settlement` causes `Sensor/phoenix-settlement-sensor` to trigger a `settlement-evt-*` `Workflow` that succeeds with `batch=event-99`.

## Milestones

### Milestone 1: Reusable `WorkflowTemplate` DAG with `withParam` Fan-Out (120-180 min)
- Run `make up LAB=jobs-as-graphs`, author `manifests/workflow-template.yaml`, apply it, and inspect executed workflows:
  ```bash
  kubectl --kubeconfig .state/jobs-as-graphs/kubeconfig -n phoenix get workflows
  ```

### Milestone 2: Argo Events JetStream `EventBus`, `EventSource`, and `Sensor` (120-180 min)
- Author `manifests/events-pipeline.yaml` and apply with `DAYZERO_KUBECONFIG=.state/jobs-as-graphs/kubeconfig work/jobs-as-graphs/apply.sh`.
- Verify the full suite with `make check LAB=jobs-as-graphs`.

## Break It

After all acceptance tests pass, run these two scenarios against your cluster and record what you observe in `work/jobs-as-graphs/NOTES.md`:

1. **Inspect JetStream EventBus, EventSource, and Sensor pods:**
   Run `kubectl --kubeconfig .state/jobs-as-graphs/kubeconfig -n phoenix get eventbus,eventsource,sensor,workflows` and confirm how Argo Events translates declarative CRs into running StatefulSet (`eventbus-default-js`) and Deployments (`phoenix-webhook-eventsource`, `phoenix-settlement-sensor`).
2. **Inspect DAG node graph in Workflow status:**
   Run `kubectl --kubeconfig .state/jobs-as-graphs/kubeconfig -n phoenix get workflow -o jsonpath='{.items[0].status.nodes}'` to see how Argo Workflows tracks each `withParam` child task and its output parameters.

## Explain It

Record concise written answers in `work/jobs-as-graphs/NOTES.md` and practice explaining them aloud:

### Senior Engineering Questions
1. **DAG vs Steps:** When should you choose an Argo `dag` (`dependencies`) over linear `steps`?
2. **`WorkflowTaskResult` RBAC:** Why do Argo Workflows v3.4+/v4.x pods need `workflowtaskresults` permissions on their `ServiceAccount`?
3. **Why JetStream `EventBus`?** Why does Argo Events place NATS JetStream between `EventSource` and `Sensor` instead of having `EventSource` directly call the Kubernetes API?
4. **Parameters vs Artifacts:** When should tasks pass data via `outputs.parameters` vs S3/HTTP `outputs.artifacts`?
5. **What breaks at 10x scale?** At 10,000 workflows/day, how do `ttlStrategy`, Workflow Archive (PostgreSQL), `Synchronization` semaphores, and 3-replica JetStream prevent etcd bloat and API server throttling?

### Predict, Try, Explain (`capa`, `cnpe`)

Work through both prompts against your live cluster before reading any reference notes (reference explanations live in `labs/jobs-as-graphs/solution/EXPLANATIONS.md`; do not open `solution/` until you have finished the lab):

1. **DAG `withParam` fan-out (`capa/workflows/dag`, `capa/workflows/templates`):**
   - *Predict:* If `fanout-shards` outputs 5 shards instead of 3, how many `process-shard` pods run, and when does `aggregate` start?
   - *Try:* Run Break It step 2 and inspect the parent/child DAG node statuses.
   - *Explain:* How does `withParam` enable dynamic map-reduce pipelines without hardcoding task counts in YAML?

2. **Argo Events parameterization (`capa/events/fundamentals`, `capa/events/components-and-architecture`):**
   - *Predict:* What happens if the `Sensor` trigger omits `parameters` mapping `dataKey: body.batch_id` to `spec.arguments.parameters.0.value`?
   - *Try:* Run Break It step 1 and inspect `Sensor/phoenix-settlement-sensor` (`spec.triggers[0].template.k8s.parameters`).
   - *Explain:* How does decoupling `EventSource` -> `EventBus` -> `Sensor` allow multiple workflows to subscribe to the same settlement event stream?
