package acctest

import (
	"os"
	"testing"
)

// Lab fixtures that only exist on some test clusters. Tests that need them skip
// when they are not set, rather than defaulting to a particular lab.
const (
	EnvVMwareEndpoint  = "COHESITY_VMWARE_ENDPOINT"
	EnvVMwareUsername  = "COHESITY_VMWARE_USERNAME"
	EnvVMwarePassword  = "COHESITY_REGISTRATION_VMWARE_PASSWORD" // #nosec G101 -- environment variable name, not a credential
	EnvVMwareProtectVM = "COHESITY_VMWARE_PROTECT_VM"
)

// SetLegacyVMwarePassword exposes password under the variable name that
// LastSDKv2Version reads, for test steps that run that release.
func SetLegacyVMwarePassword(t *testing.T, password string) {
	t.Helper()
	t.Setenv("COHESITY_SOURCE_VMWARE_PASSWORD", password)
}

// RequireEnv returns the values of the named environment variables in order,
// and skips the test if any of them is unset.
func RequireEnv(t *testing.T, names ...string) []string {
	t.Helper()
	values := make([]string, len(names))
	for i, name := range names {
		values[i] = os.Getenv(name)
		if values[i] == "" {
			t.Skipf("%s must be set for this acceptance test", name)
		}
	}
	return values
}
