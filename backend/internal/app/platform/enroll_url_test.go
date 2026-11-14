package platform

import "testing"

func TestEnrollURL(t *testing.T) {
	for _, tc := range []struct{ base, code, want string }{
		{"https://dev.listener.kodama.house", "0fe1a234", "https://dev.listener.kodama.house/l/enroll/0fe1a234"},
		{"https://donor.kodama.house/", "0fe1a234", "https://donor.kodama.house/l/enroll/0fe1a234"},
		{"https://local.kodama.house:5443", "a b/c", "https://local.kodama.house:5443/l/enroll/a%20b%2Fc"},
	} {
		if got := enrollURL(tc.base, tc.code); got != tc.want {
			t.Errorf("enrollURL(%q, %q) = %q, want %q", tc.base, tc.code, got, tc.want)
		}
	}
}
