package platform

import "testing"

func TestLocalPath(t *testing.T) {
	for next, want := range map[string]bool{
		"/": true, "/presences/1?tab=voice": true, "/a//b": true,
		"": false, "presences": false, "https://example.com": false,
		"//example.com/x": false, `/\example.com`: false, "/\t/example.com": false,
	} {
		if got := localPath(next); got != want {
			t.Errorf("localPath(%q) = %v, want %v", next, got, want)
		}
	}
}
