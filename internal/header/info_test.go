package header_test

import (
	"testing"

	"github.com/VictorArsjad/tardis/internal/header"
	_ "github.com/VictorArsjad/tardis/internal/testkit" // defines the -update flag
)

func TestHEAD1_ParseInfo(t *testing.T) {
	redis6 := "# Server\r\nredis_version:6.0.20\r\nredis_mode:standalone\r\n# Clients\r\nconnected_clients:3\r\n" +
		"# Memory\r\nused_memory:1048576\r\nused_memory_human:1.00M\r\n# Replication\r\nrole:master\r\nconnected_slaves:0\r\n"
	redis7 := "# Server\r\nredis_version:7.4.1\r\nredis_mode:standalone\r\n# Clients\r\nconnected_clients:12\r\n" +
		"# Memory\r\nused_memory_human:2.50M\r\n# Replication\r\nrole:slave\r\nmaster_host:10.0.0.1\r\n"
	valkey7 := "# Server\r\nredis_version:7.2.4\r\nvalkey_version:7.2.9\r\nserver_name:valkey\r\n" +
		"# Clients\r\nconnected_clients:1\r\n# Memory\r\nused_memory_human:900.00K\r\n# Replication\r\nrole:master\r\n"
	valkey8 := "# Server\r\nredis_version:7.2.4\r\nserver_name:valkey\r\nvalkey_version:8.0.1\r\n" +
		"# Clients\r\nconnected_clients:5\r\n# Memory\r\nused_memory_human:3.10M\r\n# Replication\r\nrole:master\r\n"

	tests := []struct {
		name string
		in   string
		want header.Info
	}{
		{"redis 6", redis6, header.Info{Server: "Redis", Version: "6.0.20", Role: "master", Memory: "1.00M", Clients: "3"}},
		{"redis 7 replica", redis7, header.Info{Server: "Redis", Version: "7.4.1", Role: "replica", Memory: "2.50M", Clients: "12"}},
		{"valkey 7", valkey7, header.Info{Server: "Valkey", Version: "7.2.9", Role: "master", Memory: "900.00K", Clients: "1"}},
		{"valkey 8 reports redis_version for compatibility", valkey8, header.Info{Server: "Valkey", Version: "8.0.1", Role: "master", Memory: "3.10M", Clients: "5"}},
		{"valkey by server_name only", "redis_version:7.2.4\r\nserver_name:valkey\r\n", header.Info{Server: "Valkey", Version: "7.2.4"}},
		{"missing fields stay empty", "# Server\r\nredis_version:7.0.0\r\n", header.Info{Server: "Redis", Version: "7.0.0"}},
		{"empty reply", "", header.Info{}},
		{"lf line endings and junk lines", "junk\nredis_version:7.0.0\nrole:master\n", header.Info{Server: "Redis", Version: "7.0.0", Role: "master"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := header.ParseInfo(tc.in); got != tc.want {
				t.Errorf("ParseInfo = %+v\nwant        %+v", got, tc.want)
			}
		})
	}
}
