package cli

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"time"

	"go.datum.net/datumctl/plugin"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"

	"go.datum.net/env/internal/store"
)

// KubeStore opens the project's control plane with datumctl's credentials. A
// fresh token is fetched for every request, since plugin tokens are
// short-lived and set may wait on prompts.
func KubeStore(_ context.Context, project string) (store.Store, error) {
	pc := plugin.Context()
	pc.Project = project
	host, err := pc.ControlPlaneURL()
	if err != nil {
		return nil, err
	}
	cfg := &rest.Config{
		Host:            host,
		UserAgent:       "datumctl-env",
		Timeout:         30 * time.Second,
		TLSClientConfig: rest.TLSClientConfig{CAFile: os.Getenv("DATUM_CA_FILE")},
		WrapTransport: func(rt http.RoundTripper) http.RoundTripper {
			return tokenTransport{next: rt}
		},
	}
	c, err := kubernetes.NewForConfig(cfg)
	if err != nil {
		return nil, fmt.Errorf("building API client: %w", err)
	}
	return store.NewKube(c), nil
}

type tokenTransport struct{ next http.RoundTripper }

func (t tokenTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	token, err := plugin.Token()
	if err != nil {
		return nil, fmt.Errorf("getting credentials (try 'datumctl login'): %w", err)
	}
	req = req.Clone(req.Context())
	req.Header.Set("Authorization", "Bearer "+token)
	return t.next.RoundTrip(req)
}
