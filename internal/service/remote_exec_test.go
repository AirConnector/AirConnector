package service

import (
	"testing"
)

func TestShellQuote(t *testing.T) {
	cases := map[string]string{
		"simple":        "'simple'",
		"a b":           "'a b'",
		"it's":          `'it'\''s'`,
		"; rm -rf /tmp": "'; rm -rf /tmp'",
	}
	for input, want := range cases {
		if got := ShellQuote(input); got != want {
			t.Fatalf("ShellQuote(%q)=%q, want %q", input, got, want)
		}
	}
}

func TestParseMetrics(t *testing.T) {
	raw := `0.15 0.22 0.18 1/234 5678
__AC_MEM__
MemTotal:        4194304 kB
MemAvailable:    3145728 kB
__AC_DISK__
/dev/sda1      10485760 4404019 6081741  42% /
`
	info, err := ParseMetrics(raw)
	if err != nil {
		t.Fatal(err)
	}
	if len(info.Load) != 3 || info.Load[0] != 0.15 || info.Load[2] != 0.18 {
		t.Fatalf("unexpected load: %+v", info.Load)
	}
	if info.MemTotalMB != 4096 || info.MemUsedMB != 1024 {
		t.Fatalf("unexpected memory: %+v", info)
	}
	if info.DiskPercent != 42 {
		t.Fatalf("unexpected disk percent: %d", info.DiskPercent)
	}
}

func TestParseMetricsRejectsMalformed(t *testing.T) {
	for _, raw := range []string{"", "garbage", "0.1 0.2 0.3"} {
		if _, err := ParseMetrics(raw); err == nil {
			t.Fatalf("expected error for %q", raw)
		}
	}
}
