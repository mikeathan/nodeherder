package main

import (
	"fmt"
	"net/http"
	"os"
	"time"
)

// healthcheckTimeout bounds the in-image readiness probe. Docker's healthcheck has its
// own timeout; this one keeps a wedged listener from hanging the probe process.
const healthcheckTimeout = 3 * time.Second

// probeReadiness performs one readiness request. Only a 200 response means ready; every
// transport error and non-200 status is a failure.
func probeReadiness(client *http.Client, url string) error {
	response, err := client.Get(url)
	if err != nil {
		return err
	}
	defer func() { _ = response.Body.Close() }()
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("readiness status %d", response.StatusCode)
	}
	return nil
}

// newHealthcheckClient returns the bounded client used by the in-image probe. A
// redirect is not readiness, so the last response is returned without following it.
func newHealthcheckClient() *http.Client {
	return &http.Client{
		Timeout:       healthcheckTimeout,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

// runHealthcheck probes the readiness route on the local listener and returns the
// process exit code. It never loads environment files or opens application stores.
func runHealthcheck(port int) int {
	url := fmt.Sprintf("http://127.0.0.1:%d/readyz", port)
	if err := probeReadiness(newHealthcheckClient(), url); err != nil {
		fmt.Fprintf(os.Stderr, "healthcheck failed: %v\n", err)
		return 1
	}
	return 0
}
