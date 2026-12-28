// Package fleet implements concurrent Kubernetes cluster health checks and
// Prometheus instrumentation for wren-health.
package fleet

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/clientcmd"
	clientcmdapi "k8s.io/client-go/tools/clientcmd/api"
)

// Target represents one Kubernetes cluster context to probe.
type Target struct {
	Name       string
	RESTConfig *rest.Config
}

// LoadTargets loads target cluster contexts exclusively from explicit kubeconfig
// files (never reading ~/.kube/config). If fromEnv is true, kubeconfigSpec is
// split using filepath.SplitList; otherwise it is treated as a single file path.
func LoadTargets(kubeconfigSpec string, fromEnv bool, contextsCSV string) ([]Target, error) {
	if strings.TrimSpace(kubeconfigSpec) == "" {
		return nil, errors.New("kubeconfig path is required (pass --kubeconfig or set KUBECONFIG)")
	}

	var paths []string
	if fromEnv {
		for _, p := range filepath.SplitList(kubeconfigSpec) {
			trimmed := strings.TrimSpace(p)
			if trimmed != "" {
				paths = append(paths, trimmed)
			}
		}
	} else {
		paths = []string{kubeconfigSpec}
	}
	if len(paths) == 0 {
		return nil, errors.New("no kubeconfig paths provided")
	}

	merged := clientcmdapi.NewConfig()
	for _, p := range paths {
		info, err := os.Stat(p)
		if err != nil {
			return nil, fmt.Errorf("stat kubeconfig %q: %w", p, err)
		}
		if info.IsDir() {
			return nil, fmt.Errorf("kubeconfig path %q is a directory", p)
		}
		cfg, err := clientcmd.LoadFromFile(p)
		if err != nil {
			return nil, fmt.Errorf("load kubeconfig %q: %w", p, err)
		}
		mergeConfig(merged, cfg)
	}

	if len(merged.Contexts) == 0 {
		return nil, errors.New("kubeconfig contains no contexts")
	}

	selectedNames, err := selectContextNames(merged, contextsCSV)
	if err != nil {
		return nil, err
	}

	targets := make([]Target, 0, len(selectedNames))
	for _, name := range selectedNames {
		clientCfg := clientcmd.NewNonInteractiveClientConfig(*merged, name, &clientcmd.ConfigOverrides{}, nil)
		restCfg, err := clientCfg.ClientConfig()
		if err != nil {
			return nil, fmt.Errorf("build REST config for context %q: %w", name, err)
		}
		targets = append(targets, Target{
			Name:       name,
			RESTConfig: restCfg,
		})
	}
	return targets, nil
}

func mergeConfig(dst, src *clientcmdapi.Config) {
	for k, v := range src.Clusters {
		if _, exists := dst.Clusters[k]; !exists {
			dst.Clusters[k] = v
		}
	}
	for k, v := range src.Contexts {
		if _, exists := dst.Contexts[k]; !exists {
			dst.Contexts[k] = v
		}
	}
	for k, v := range src.AuthInfos {
		if _, exists := dst.AuthInfos[k]; !exists {
			dst.AuthInfos[k] = v
		}
	}
	if dst.CurrentContext == "" {
		dst.CurrentContext = src.CurrentContext
	}
}

func selectContextNames(cfg *clientcmdapi.Config, contextsCSV string) ([]string, error) {
	if contextsCSV == "" {
		names := make([]string, 0, len(cfg.Contexts))
		for name := range cfg.Contexts {
			names = append(names, name)
		}
		sort.Strings(names)
		return names, nil
	}

	seen := make(map[string]struct{})
	var names []string
	for _, raw := range strings.Split(contextsCSV, ",") {
		name := strings.TrimSpace(raw)
		if name == "" {
			continue
		}
		if _, ok := cfg.Contexts[name]; !ok {
			return nil, fmt.Errorf("requested context %q not found in kubeconfig", name)
		}
		if _, dup := seen[name]; dup {
			continue
		}
		seen[name] = struct{}{}
		names = append(names, name)
	}
	if len(names) == 0 {
		return nil, errors.New("--contexts did not specify any valid context names")
	}
	sort.Strings(names)
	return names, nil
}
