package provider

import (
	"os"
	"strings"
	"testing"
)

// AIsa (aisa.one) is a preset: OpenAI-compatible chat completions at
// api.aisa.one/v1 and a key. Its docs name no Responses or Messages
// endpoint, so only Chat is set.
func TestAIsaPreset(t *testing.T) {
	p, err := FromPreset("aisa")
	if err != nil {
		t.Fatal(err)
	}
	if p.Name != "AIsa" || p.Icon != "aisa" || p.Chat != "https://api.aisa.one/v1" || p.KeysURL == "" {
		t.Fatalf("%+v", p)
	}
	if p.Responses != "" || p.Anthropic != "" {
		t.Fatalf("endpoints its docs don't name are set: %q %q", p.Responses, p.Anthropic)
	}
	if pr := Preset("aisa"); pr == nil || pr.Kind != KindRelay || pr.NoKey {
		t.Fatalf("%+v", pr)
	}
	im, _ := imported("x", "k", endpoints{chat: "https://api.aisa.one/v1/"}, nil)
	if im.Preset != "aisa" {
		t.Fatalf("imported: %+v", im)
	}
}

// TrustedRouter is a preset: an OpenAI-compatible router at
// api.trustedrouter.com/v1 and a key, with no other endpoint documented.
func TestTrustedRouterPreset(t *testing.T) {
	p, err := FromPreset("trustedrouter")
	if err != nil {
		t.Fatal(err)
	}
	if p.Name != "TrustedRouter" || p.Icon != "trustedrouter" || p.Chat != "https://api.trustedrouter.com/v1" || p.KeysURL == "" {
		t.Fatalf("%+v", p)
	}
	if p.Responses != "" || p.Anthropic != "" {
		t.Fatalf("endpoints its docs don't name are set: %q %q", p.Responses, p.Anthropic)
	}
	if pr := Preset("trustedrouter"); pr == nil || pr.Kind != KindRelay || pr.NoKey {
		t.Fatalf("%+v", pr)
	}
	im, _ := imported("x", "k", endpoints{chat: "https://api.trustedrouter.com/v1/"}, nil)
	if im.Preset != "trustedrouter" {
		t.Fatalf("imported: %+v", im)
	}
}

// Each icon file exists and takes the text colour, as the other presets' do.
func TestTokenRelayPresetIcons(t *testing.T) {
	for _, name := range []string{"aisa.svg", "trustedrouter.svg"} {
		b, err := os.ReadFile("../gui/assets/icons/" + name)
		if err != nil || !strings.Contains(string(b), "currentColor") {
			t.Fatalf("%s: %v", name, err)
		}
	}
}
