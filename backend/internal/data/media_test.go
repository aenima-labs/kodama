package data

import "testing"

func TestNormalizeMediaMIME(t *testing.T) {
	cases := []struct {
		header, filename, want string
		ok                     bool
	}{
		{"image/jpeg", "a.jpg", "image/jpeg", true},
		{"video/mp4", "clip.mp4", "video/mp4", true},
		{"application/octet-stream", "photo.PNG", "image/png", true},
		{"", "holiday.mov", "video/quicktime", true},
		{"text/plain", "notes.txt", "text/plain", false},
		{"application/pdf", "scan.pdf", "application/pdf", false},
		{"image/jpeg; charset=binary", "x.jpg", "image/jpeg", true},
	}
	for _, tc := range cases {
		got, ok := NormalizeMediaMIME(tc.header, tc.filename)
		if ok != tc.ok || (ok && got != tc.want) {
			t.Errorf("NormalizeMediaMIME(%q, %q) = %q, %v; want %q, %v",
				tc.header, tc.filename, got, ok, tc.want, tc.ok)
		}
	}
}
