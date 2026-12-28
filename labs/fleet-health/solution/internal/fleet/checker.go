package fleet

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"k8s.io/client-go/rest"
)

const (
	StatusHealthy   = "healthy"
	StatusUnhealthy = "unhealthy"
	StatusTimeout   = "timeout"
)

// Report is the deterministic JSON output emitted in one-shot mode.
type Report struct {
	CheckedAt string          `json:"checked_at"`
	Summary   Summary         `json:"summary"`
	Clusters  []ClusterResult `json:"clusters"`
}

// Summary aggregates fleet check counts and total wall-clock duration.
type Summary struct {
	Total      int   `json:"total"`
	Healthy    int   `json:"healthy"`
	Unhealthy  int   `json:"unhealthy"`
	DurationMS int64 `json:"duration_ms"`
}

// ClusterResult captures the outcome of probing one cluster API server.
type ClusterResult struct {
	Name          string        `json:"name"`
	Healthy       bool          `json:"healthy"`
	Status        string        `json:"status"`
	LatencyMS     int64         `json:"latency_ms"`
	APIReady      bool          `json:"api_ready"`
	ServerVersion string        `json:"server_version"`
	Error         string        `json:"error,omitempty"`
	Duration      time.Duration `json:"-"`
}

type clusterClient struct {
	name      string
	baseURL   string
	client    *http.Client
	transport *http.Transport
	initErr   error
}

// Checker executes bounded concurrent health checks across a fixed target set
// while reusing per-cluster HTTP transports cleanly across cycles.
type Checker struct {
	clients []clusterClient
	metrics *Metrics
}

// NewChecker initializes per-cluster TLS HTTP clients for all targets.
// Each cluster transport bounds TCP dial, TLS handshake, and response header
// waits to timeout so abandoned background dials cannot leak goroutines on
// blackholed endpoints.
func NewChecker(targets []Target, metrics *Metrics, timeout time.Duration) *Checker {
	clients := make([]clusterClient, len(targets))
	for i, target := range targets {
		clients[i] = buildClusterClient(target, timeout)
	}
	return &Checker{
		clients: clients,
		metrics: metrics,
	}
}

func buildClusterClient(target Target, timeout time.Duration) clusterClient {
	cc := clusterClient{name: target.Name}
	if target.RESTConfig == nil {
		cc.initErr = errors.New("nil REST config")
		return cc
	}
	baseURL := strings.TrimRight(target.RESTConfig.Host, "/")
	if baseURL == "" {
		cc.initErr = errors.New("empty cluster server URL")
		return cc
	}
	if !strings.HasPrefix(baseURL, "http://") && !strings.HasPrefix(baseURL, "https://") {
		baseURL = "https://" + baseURL
	}
	cc.baseURL = baseURL

	tlsCfg, err := rest.TLSConfigFor(target.RESTConfig)
	if err != nil {
		cc.initErr = fmt.Errorf("configure TLS: %w", err)
		return cc
	}

	dialTimeout := timeout
	if dialTimeout <= 0 {
		dialTimeout = 5 * time.Second
	}

	transport := &http.Transport{
		TLSClientConfig: tlsCfg,
		DialContext: (&net.Dialer{
			Timeout:   dialTimeout,
			KeepAlive: 30 * time.Second,
		}).DialContext,
		ForceAttemptHTTP2:     true,
		MaxIdleConns:          4,
		MaxIdleConnsPerHost:   4,
		IdleConnTimeout:       30 * time.Second,
		TLSHandshakeTimeout:   dialTimeout,
		ResponseHeaderTimeout: dialTimeout,
	}

	rt, err := rest.HTTPWrappersForConfig(target.RESTConfig, transport)
	if err != nil {
		cc.initErr = fmt.Errorf("configure HTTP wrappers: %w", err)
		return cc
	}

	cc.transport = transport
	cc.client = &http.Client{Transport: rt}
	return cc
}

// Close releases idle HTTP connections across all cluster transports.
func (c *Checker) Close() {
	for i := range c.clients {
		if c.clients[i].transport != nil {
			c.clients[i].transport.CloseIdleConnections()
		}
	}
}

// CheckAll checks every configured cluster using at most concurrency workers
// and an isolated timeout per cluster.
func (c *Checker) CheckAll(ctx context.Context, concurrency int, timeout time.Duration) (Report, error) {
	started := time.Now()
	total := len(c.clients)
	results := make([]ClusterResult, total)

	workers := concurrency
	if workers > total {
		workers = total
	}
	if workers < 1 {
		workers = 1
	}

	jobs := make(chan int, total)
	for i := 0; i < total; i++ {
		jobs <- i
	}
	close(jobs)

	var wg sync.WaitGroup
	wg.Add(workers)
	for w := 0; w < workers; w++ {
		go func() {
			defer wg.Done()
			for idx := range jobs {
				if ctx.Err() != nil {
					return
				}
				clusterCtx, cancel := context.WithTimeout(ctx, timeout)
				results[idx] = c.checkOne(ctx, clusterCtx, c.clients[idx])
				cancel()
			}
		}()
	}
	wg.Wait()

	if err := ctx.Err(); err != nil {
		return Report{}, err
	}

	sort.Slice(results, func(i, j int) bool {
		return results[i].Name < results[j].Name
	})

	healthyCount := 0
	for _, r := range results {
		if r.Healthy {
			healthyCount++
		}
	}

	c.metrics.Record(results)

	totalDuration := time.Since(started)
	return Report{
		CheckedAt: time.Now().UTC().Format(time.RFC3339),
		Summary: Summary{
			Total:      total,
			Healthy:    healthyCount,
			Unhealthy:  total - healthyCount,
			DurationMS: totalDuration.Milliseconds(),
		},
		Clusters: results,
	}, nil
}

type versionResponse struct {
	GitVersion string `json:"gitVersion"`
}

func (c *Checker) checkOne(parentCtx, clusterCtx context.Context, cc clusterClient) ClusterResult {
	start := time.Now()
	res := ClusterResult{
		Name:   cc.name,
		Status: StatusUnhealthy,
	}

	finish := func() ClusterResult {
		elapsed := time.Since(start)
		res.Duration = elapsed
		res.LatencyMS = elapsed.Milliseconds()
		if res.LatencyMS == 0 && elapsed > 0 {
			res.LatencyMS = 1
		}
		return res
	}

	if cc.initErr != nil {
		res.Error = cc.initErr.Error()
		return finish()
	}

	// Step 1: Probe /readyz.
	readyReq, err := http.NewRequestWithContext(clusterCtx, http.MethodGet, cc.baseURL+"/readyz", nil)
	if err != nil {
		res.Error = fmt.Sprintf("build /readyz request: %v", err)
		return finish()
	}
	readyResp, err := cc.client.Do(readyReq)
	if err != nil {
		res.Status = classifyError(parentCtx, clusterCtx, err)
		res.Error = fmt.Sprintf("/readyz failed: %v", err)
		return finish()
	}
	readyBody, readErr := io.ReadAll(io.LimitReader(readyResp.Body, 64*1024))
	_ = readyResp.Body.Close()
	if readErr != nil {
		res.Status = classifyError(parentCtx, clusterCtx, readErr)
		res.Error = fmt.Sprintf("read /readyz body: %v", readErr)
		return finish()
	}
	if readyResp.StatusCode != http.StatusOK {
		res.Error = fmt.Sprintf("/readyz returned HTTP %d: %s", readyResp.StatusCode, strings.TrimSpace(string(readyBody)))
		return finish()
	}
	res.APIReady = true

	// Step 2: Fetch /version.
	verReq, err := http.NewRequestWithContext(clusterCtx, http.MethodGet, cc.baseURL+"/version", nil)
	if err != nil {
		res.Error = fmt.Sprintf("build /version request: %v", err)
		return finish()
	}
	verResp, err := cc.client.Do(verReq)
	if err != nil {
		res.Status = classifyError(parentCtx, clusterCtx, err)
		res.Error = fmt.Sprintf("/version failed: %v", err)
		return finish()
	}
	verBody, readErr := io.ReadAll(io.LimitReader(verResp.Body, 64*1024))
	_ = verResp.Body.Close()
	if readErr != nil {
		res.Status = classifyError(parentCtx, clusterCtx, readErr)
		res.Error = fmt.Sprintf("read /version body: %v", readErr)
		return finish()
	}
	if verResp.StatusCode != http.StatusOK {
		res.Error = fmt.Sprintf("/version returned HTTP %d", verResp.StatusCode)
		return finish()
	}

	var ver versionResponse
	if err := json.Unmarshal(verBody, &ver); err != nil {
		res.Error = fmt.Sprintf("decode /version JSON: %v", err)
		return finish()
	}
	if strings.TrimSpace(ver.GitVersion) == "" {
		res.Error = "/version returned empty gitVersion"
		return finish()
	}

	res.ServerVersion = ver.GitVersion
	res.Healthy = true
	res.Status = StatusHealthy
	return finish()
}

func classifyError(parentCtx, clusterCtx context.Context, err error) string {
	if parentCtx.Err() != nil {
		return StatusUnhealthy
	}
	if errors.Is(clusterCtx.Err(), context.DeadlineExceeded) || errors.Is(err, context.DeadlineExceeded) {
		return StatusTimeout
	}
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return StatusTimeout
	}
	return StatusUnhealthy
}
