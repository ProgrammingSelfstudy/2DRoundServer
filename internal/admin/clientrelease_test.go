package admin

import (
	"strings"
	"testing"
)

func TestH5ReleaseRequiresBoundManifestDigests(t *testing.T) {
	e := newEnv(t)
	_, _, super := e.tokens()
	draft := map[string]any{"platform": "h5", "version": "case-1", "manifest_url": "https://cdn.example/full.json"}
	create := func() resp { return e.do(super, "POST", "/api/client/releases", draft) }
	if got := create(); got.Status != 422 {
		t.Fatalf("missing digest: %d", got.Status)
	}
	draft["manifest_hash"] = strings.Repeat("a", 64)
	draft["boot_manifest_url"] = "https://cdn.example/boot.json"
	if got := create(); got.Status != 422 {
		t.Fatalf("unsigned boot: %d", got.Status)
	}
	draft["boot_manifest_hash"] = strings.Repeat("b", 64)
	if got := create(); got.Status != 200 || got.JSON()["boot_manifest_hash"] != draft["boot_manifest_hash"] {
		t.Fatalf("signed release: %s", got.Body)
	}
}

func TestMinimumVersionCannotSilentlyDisableGate(t *testing.T) {
	e := newEnv(t)
	_, _, super := e.tokens()
	for _, tc := range []struct {
		value  string
		status int
	}{{"1.0.x", 422}, {"1.4294967296", 422}, {"1.2.0", 200}, {"", 200}} {
		got := e.do(super, "PUT", "/api/client/config", map[string]any{"platform": "h5", "key": "min_version", "value": tc.value})
		if got.Status != tc.status {
			t.Fatalf("minimum %q: %d %s", tc.value, got.Status, got.Body)
		}
	}
}
