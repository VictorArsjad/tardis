package testkit

// Database owners for the integration tests.
//
// Packages run in parallel against one server (go test runs them at the same
// time), so a FLUSHDB in one package empties another package's data if they
// share a database. Every integration test that writes or FLUSHDBs takes its
// own database from this list, and no two tests share one. The only exception
// is a group of tests in one package that run one after another and reseed
// the same database (DBMillion).
//
//	DB 0      read-only: the header and DBSIZE checks; no test FLUSHDBs it. The raw
//	          command tests set keys under t18: and UNLINK them in Cleanup. The
//	          value tests (TestAC10_..., TestAC11_Real...) set keys under their own
//	          t10:<test>: (t11: hashes and sets, t12: lists and sorted sets) prefix
//	          and UNLINK them in Cleanup. The latency benchmark
//	          (BenchmarkNFR14_OpenKey) sets t23:nfr14:<type> keys the same way.
//	DB 1-3    read-only: the root package only SELECTs them (flags and URLs)
//	DB 4      executor: TestCONN6_SelectReachesEveryPooledConnection
//	DB 5-9    executor: TestCONN6_ConcurrentSelectsEndOnTheLastOne
//	DB 10-11  executor: TestCONN6_CallsSurviveConcurrentSelects
//	DB 12     executor: TestCONN6_SelectKeepsTLS (TLS server)
//	DB 13     executor: TestCONN6_SelectKeepsAuth
//	DB 14     app: the 1M-key tests (AC-5, AC-6b and the benchmark)
//	DB 15     app: TestAC9_RealHyperLogLogListedAsUnsupported
//
// A new integration test that writes a database takes an unused number from
// the list above, or the table is extended with one.
const (
	// Read-only: the root package's flag and URL tests.
	DBReadOnlyURL      = 1 // AC-2: a rediss:// URL and REDIS_URL
	DBReadOnlyFlag     = 2 // AC-1 and AC-2 plain URL: -n and the URL path
	DBReadOnlyOverride = 3 // AC-2: -n overrides REDIS_URL

	// Writers, one per test.
	DBPooledConns = 4
	DBSelectTLS   = 12
	DBSelectAuth  = 13
	DBMillion     = 14
	DBTypes       = 15
)

// DBsConcurrentSelect are the five databases of the concurrent-SELECT test.
// Database DBsConcurrentSelect[k] is seeded with k+1 keys, so DBSIZE names it.
var DBsConcurrentSelect = [5]int{5, 6, 7, 8, 9}

// DBsSurviveSelect are the two databases the calls-survive test switches between.
var DBsSurviveSelect = [2]int{10, 11}
