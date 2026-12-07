package redact

import (
	"strings"
	"testing"
)

func TestSecrets(t *testing.T) {
	for _, in := range []string{
		`token=abc123XYZ`, `{"token":"abc123XYZ"}`, `developerToken: abc123XYZ`,
		`Authorization: Bearer abc123XYZ`, `?uid=1&token=abc123XYZ&x=2`, `api_key=abc123XYZ`,
	} {
		out := Secrets(in)
		if strings.Contains(out, "abc123XYZ") || !strings.Contains(out, "<redacted>") {
			t.Errorf("Secrets(%q) = %q", in, out)
		}
	}
	if s := "kill [ground] streak 2"; Secrets(s) != s {
		t.Errorf("changed plain text: %q", Secrets(s))
	}
}

func TestReport(t *testing.T) {
	in := `12:34:56 PlayerOne destroyed foo; lovense https://192-168-1-5.lovense.club:30010 ` +
		`and http://192.168.1.5:20010, pc https://127-0-0-1.lovense.club:30010, wt http://127.0.0.1:8111, ` +
		`v6 fe80::1:2:3 and ::1, config /home/alice/.config/LoveThunder/config.json token=s3cr3t playerone`
	out := Report(in, Options{Nickname: "PlayerOne", Home: "/home/alice"})
	for _, bad := range []string{"PlayerOne", "playerone", "192.168.1.5", "192-168-1-5", "fe80::1", "alice", "s3cr3t"} {
		if strings.Contains(out, bad) {
			t.Errorf("%q left in %q", bad, out)
		}
	}
	for _, keep := range []string{"12:34:56", "127.0.0.1:8111", "127-0-0-1.lovense.club", "::1", "~/.config/LoveThunder"} {
		if !strings.Contains(out, keep) {
			t.Errorf("%q lost in %q", keep, out)
		}
	}
}
