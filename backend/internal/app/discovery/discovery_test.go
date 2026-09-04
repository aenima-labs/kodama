package discovery

import "testing"

func TestSanitizeMdnsHost(t *testing.T) {
	t.Parallel()
	tests := map[string]struct {
		in   string
		want string
	}{
		"strips_single_local_suffix":    {in: "macbook.local", want: "macbook"},
		"strips_trailing_dot":           {in: "macbook.local.", want: "macbook"},
		"strips_doubled_local":          {in: "antons-mainbook-pro.local.local", want: "antons-mainbook-pro"},
		"strips_doubled_local_with_dot": {in: "antons-mainbook-pro.local.local.", want: "antons-mainbook-pro"},
		"strips_repeated_local":         {in: "macbook.local.local.local", want: "macbook"},
		"plain_hostname_unchanged":      {in: "macbook", want: "macbook"},
		"non_local_suffix_kept":         {in: "macbook.lan", want: "macbook.lan"},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			got := sanitizeMdnsHost(tc.in)
			if got != tc.want {
				t.Fatalf("sanitizeMdnsHost(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}
