package library

import "testing"

// AIsa's tool server is offered by the market: a remote server at
// mcp.aisa.one that takes the user's key as a Bearer header, and is not
// installed until the user adds a key.
func TestAIsaServer(t *testing.T) {
	m := AIsaServer()
	if m.ID != "aisa" || m.Transport != "http" || m.server.URL != "https://mcp.aisa.one/mcp" {
		t.Fatalf("%+v", m)
	}
	if len(m.Inputs) != 1 {
		t.Fatalf("inputs: %+v", m.Inputs)
	}
	in := m.Inputs[0]
	if in.Where != "header" || in.Key != "Authorization" || !in.Secret || !in.Required || in.format != "Bearer {}" {
		t.Fatalf("input: %+v", in)
	}
	found := false
	for _, f := range featured {
		if f.ID == "aisa" {
			found = true
		}
	}
	if !found {
		t.Fatal("not in the featured list")
	}
}
