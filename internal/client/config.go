package client

// Config holds the resolved provider settings used to reach a Cohesity cluster.
type Config struct {
	ClusterVIP         string
	ClusterUsername    string
	ClusterPassword    string
	SupportPassword    string
	ClusterDomain      string
	CACertificate      string
	TLSServerName      string
	InsecureSkipVerify bool
}
