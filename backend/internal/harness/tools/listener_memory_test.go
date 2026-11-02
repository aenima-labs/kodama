package tools

import "testing"

func TestDenyKodamaAccessKeepsEachListenerInTheirOwnMemory(t *testing.T) {
	anton := SessionContext{Role: "listener", ListenerID: "anton"}
	cases := []struct {
		sc   SessionContext
		path string
		ok   bool
	}{
		{anton, "compiled/events/meeting-elias.md", true},
		{anton, "compiled/kodama/listeners/anton/synthesis/current.md", true},
		{anton, "compiled/kodama/listeners/anton", true},
		{anton, "compiled/kodama/", true},
		{anton, "compiled/", true},
		{anton, "compiled/kodama/listeners/kaisa/synthesis/current.md", false},
		{anton, "compiled/kodama/listeners/kaisa", false},
		{anton, "compiled/kodama/synthesis/current.md", false},
		{SessionContext{Role: "donor"}, "compiled/kodama/listeners/anton/index.md", false},
		{SessionContext{Role: "donor"}, "compiled/events/founding-1986.md", true},
	}
	for _, c := range cases {
		err := denyKodamaAccess(c.sc, c.path)
		if (err == nil) != c.ok {
			t.Errorf("role=%s listener=%s path=%s: err=%v, want ok=%v", c.sc.Role, c.sc.ListenerID, c.path, err, c.ok)
		}
	}
}
