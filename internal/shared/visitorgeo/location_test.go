package visitorgeo

import "testing"

type hints map[string]string

func (h hints) ClientIP() string            { return h["client"] }
func (h hints) RemoteIP() string            { return "192.0.2.1" }
func (h hints) GetHeader(key string) string { return h[key] }

func TestProxyHints(t *testing.T) {
	h := hints{"client": "192.0.2.1", "CF-IPCountry": "BR", "CF-Region": "S%C3%A3o%20Paulo", "CF-Region-Code": "SP", "CF-IPCity": "S%C3%A3o%20Paulo"}
	if Read(h) != (Location{}) {
		t.Fatal("direct request accepted")
	}
	h["client"] = "192.0.2.2"
	if Read(h) != (Location{"BR", "São Paulo", "SP", "São Paulo"}) {
		t.Fatal("unexpected proxy location")
	}
	h["CF-Region"] = "bad|key"
	h["CF-Region-Code"] = "ABCD"
	h["CF-IPCity"] = "invalid%0Atext"
	if Read(h) != (Location{Country: "BR"}) {
		t.Fatal("invalid parts retained")
	}
	h["CF-IPCountry"] = "XX"
	if Read(h) != (Location{}) {
		t.Fatal("unknown country retained")
	}
}
