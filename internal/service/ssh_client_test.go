package service

import "testing"

func TestParseOSRelease(t *testing.T) {
	cases := []struct {
		name        string
		raw         string
		wantName    string
		wantVersion string
		wantPretty  string
	}{
		{
			name: "ubuntu",
			raw: `NAME="Ubuntu"
VERSION="22.04.4 LTS (Jammy Jellyfish)"
ID=ubuntu
ID_LIKE=debian
VERSION_ID="22.04"
PRETTY_NAME="Ubuntu 22.04.4 LTS"`,
			wantName:    "ubuntu",
			wantVersion: "22.04",
			wantPretty:  "Ubuntu 22.04.4 LTS",
		},
		{
			name: "debian",
			raw: `PRETTY_NAME="Debian GNU/Linux 11 (bullseye)"
NAME="Debian GNU/Linux"
VERSION_ID="11"
VERSION="11 (bullseye)"
ID=debian`,
			wantName:    "debian",
			wantVersion: "11",
			wantPretty:  "Debian GNU/Linux 11 (bullseye)",
		},
		{
			name: "alpine",
			raw: `NAME="Alpine Linux"
ID=alpine
VERSION_ID=3.19.1
PRETTY_NAME="Alpine Linux v3.19"`,
			wantName:    "alpine",
			wantVersion: "3.19",
			wantPretty:  "Alpine Linux v3.19",
		},
		{
			name:        "centos redhat-release fallback",
			raw:         "CentOS Linux release 7.9.2009 (Core)",
			wantName:    "centos",
			wantVersion: "7.9",
			wantPretty:  "CentOS Linux release 7.9.2009 (Core)",
		},
		{
			name:        "rocky redhat-release fallback",
			raw:         "Rocky Linux release 9.3 (Blue Onyx)",
			wantName:    "rocky",
			wantVersion: "9.3",
			wantPretty:  "Rocky Linux release 9.3 (Blue Onyx)",
		},
		{
			name:        "rhel fallback",
			raw:         "Red Hat Enterprise Linux release 8.9 (Ootpa)",
			wantName:    "rhel",
			wantVersion: "8.9",
			wantPretty:  "Red Hat Enterprise Linux release 8.9 (Ootpa)",
		},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			info, err := ParseOSRelease(test.raw)
			if err != nil {
				t.Fatal(err)
			}
			if info.Name != test.wantName || info.Version != test.wantVersion || info.PrettyName != test.wantPretty {
				t.Fatalf("got %+v, want %s %s %q", info, test.wantName, test.wantVersion, test.wantPretty)
			}
		})
	}
}

func TestParseOSReleaseRejectsUnknown(t *testing.T) {
	if _, err := ParseOSRelease("this is not a release file"); err == nil {
		t.Fatal("expected parse error")
	}
}

func TestNormalizeVersion(t *testing.T) {
	cases := map[string]string{
		`"22.04"`: "22.04",
		"3.19.1":  "3.19",
		"7":       "7",
		"*":       "*",
	}
	for input, want := range cases {
		if got := normalizeVersion(input); got != want {
			t.Fatalf("normalizeVersion(%q) = %q, want %q", input, got, want)
		}
	}
}
