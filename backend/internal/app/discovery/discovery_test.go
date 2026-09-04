package discovery

import (
	"net"
	"testing"
)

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

func TestAdvertisableIPs(t *testing.T) {
	t.Parallel()
	ipnet := func(cidr string) net.Addr {
		t.Helper()
		ip, n, err := net.ParseCIDR(cidr)
		if err != nil {
			t.Fatalf("ParseCIDR(%q): %v", cidr, err)
		}
		return &net.IPNet{IP: ip, Mask: n.Mask}
	}

	tests := map[string]struct {
		addrs []net.Addr
		want  []string
	}{
		"prefers_rfc1918_over_cgnat_and_link_local": {
			addrs: []net.Addr{
				ipnet("100.71.103.4/32"),
				ipnet("169.254.194.173/16"),
				ipnet("192.168.68.62/24"),
				ipnet("127.0.0.1/8"),
			},
			want: []string{"192.168.68.62"},
		},
		"keeps_every_rfc1918_address": {
			addrs: []net.Addr{
				ipnet("10.8.0.2/24"),
				ipnet("192.168.68.62/24"),
			},
			want: []string{"10.8.0.2", "192.168.68.62"},
		},
		"falls_back_to_cgnat_when_no_lan": {
			addrs: []net.Addr{
				ipnet("100.71.103.4/32"),
				ipnet("169.254.1.1/16"),
				ipnet("127.0.0.1/8"),
			},
			want: []string{"100.71.103.4"},
		},
		"skips_loopback_and_link_local_only": {
			addrs: []net.Addr{
				ipnet("127.0.0.1/8"),
				ipnet("169.254.194.173/16"),
			},
			want: nil,
		},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			got := advertisableIPs(tc.addrs)
			if len(got) != len(tc.want) {
				t.Fatalf("advertisableIPs() = %v, want %v", got, tc.want)
			}
			for i := range got {
				if got[i] != tc.want[i] {
					t.Fatalf("advertisableIPs() = %v, want %v", got, tc.want)
				}
			}
		})
	}
}
