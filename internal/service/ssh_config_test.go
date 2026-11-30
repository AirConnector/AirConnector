package service

import "testing"

func TestParseSSHConfig(t *testing.T) {
	content := `
# global defaults
Host web1
  HostName 10.0.0.10
  Port 2222
  User deploy

Host db1 db-alias
  HostName db.internal
  User root

Host *.example.com
  User ignored

Host wildcard-?
  HostName ignored

Host *
  User ignored

Host equals
  HostName=eq.local
  Port=2200
  User=ops
`
	hosts := ParseSSHConfig(content)
	if len(hosts) != 3 {
		t.Fatalf("got %d hosts, want 3: %+v", len(hosts), hosts)
	}
	if hosts[0].Name != "web1" || hosts[0].Host != "10.0.0.10" || hosts[0].Port != 2222 || hosts[0].Username != "deploy" {
		t.Fatalf("unexpected first host: %+v", hosts[0])
	}
	if hosts[1].Name != "db1" || hosts[1].Host != "db.internal" || hosts[1].Port != 22 {
		t.Fatalf("unexpected second host: %+v", hosts[1])
	}
	if hosts[2].Name != "equals" || hosts[2].Host != "eq.local" || hosts[2].Port != 2200 || hosts[2].Username != "ops" {
		t.Fatalf("unexpected third host: %+v", hosts[2])
	}
}

func TestParseSSHConfigFallsBackToAlias(t *testing.T) {
	hosts := ParseSSHConfig("Host direct\n  User deploy\n")
	if len(hosts) != 1 || hosts[0].Host != "direct" {
		t.Fatalf("unexpected result: %+v", hosts)
	}
}
