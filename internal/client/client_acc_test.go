package client

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/cohesity/go-sdk/v2/client/platform"
)

// TestAccClient_getCluster logs in to the cluster described by COHESITY_* environment
// variables and reads its details. It runs only when TF_ACC is set.
func TestAccClient_getCluster(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("set TF_ACC=1 and COHESITY_* environment variables to run")
	}

	cfg := Config{
		ClusterVIP:         os.Getenv("COHESITY_IP"),
		ClusterUsername:    os.Getenv("COHESITY_USERNAME"),
		ClusterPassword:    os.Getenv("COHESITY_PASSWORD"),
		ClusterDomain:      os.Getenv("COHESITY_DOMAIN"),
		TLSServerName:      os.Getenv("COHESITY_TLS_SERVER_NAME"),
		InsecureSkipVerify: os.Getenv("COHESITY_INSECURE_SKIP_VERIFY") == "true",
	}
	if cfg.ClusterDomain == "" {
		cfg.ClusterDomain = "LOCAL"
	}
	if f := os.Getenv("COHESITY_CA_CERT_FILE"); f != "" {
		pem, err := os.ReadFile(f)
		if err != nil {
			t.Fatalf("reading COHESITY_CA_CERT_FILE: %s", err)
		}
		cfg.CACertificate = string(pem)
	}

	c, err := New(cfg)
	if err != nil {
		t.Fatalf("New: %s", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	resp, err := c.V2.Platform.GetCluster(platform.NewGetClusterParamsWithContext(ctx), nil)
	if err != nil {
		t.Fatalf("GetCluster: %s", err)
	}
	cluster := resp.Payload
	t.Logf("connected: name=%s version=%s", deref(cluster.Name), deref(cluster.SwVersion))
}

func deref(s *string) string {
	if s == nil {
		return "<nil>"
	}
	return *s
}
