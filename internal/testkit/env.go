package testkit

import "os"

// Names of the variables that point integration tests at servers.
const (
	EnvRedis        = "TARDIS_TEST_REDIS"
	EnvRedisTLS     = "TARDIS_TEST_REDIS_TLS"
	EnvRedisCluster = "TARDIS_TEST_REDIS_CLUSTER"
	// EnvRedisTLSCA is the path of the CA certificate that signed the TLS server.
	EnvRedisTLSCA = "TARDIS_TEST_REDIS_TLS_CA"
)

// Server returns the address in env var name. A missing variable skips the
// test locally and fails it when CI=true.
func Server(t TB, name string) string {
	t.Helper()
	if v := os.Getenv(name); v != "" {
		return v
	}
	if os.Getenv("CI") == "true" {
		t.Fatalf("%s is not set; in CI a missing server must fail, not skip", name)
	} else {
		t.Skipf("%s is not set; run `make test-integration`", name)
	}
	return ""
}
