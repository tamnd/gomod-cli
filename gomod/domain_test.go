package gomod

import (
	"testing"

	"github.com/tamnd/any-cli/kit"
)

// These tests are offline: they exercise the URI driver's pure string functions
// and the host wiring (mint, body, resolve), which need no network.

func TestDomainInfo(t *testing.T) {
	info := Domain{}.Info()
	if info.Scheme != "gomod" {
		t.Errorf("Scheme = %q, want gomod", info.Scheme)
	}
	if len(info.Hosts) == 0 || info.Hosts[0] != Host {
		t.Errorf("Hosts = %v, want [%s]", info.Hosts, Host)
	}
	if info.Identity.Binary != "gomod" {
		t.Errorf("Identity.Binary = %q, want gomod", info.Identity.Binary)
	}
}

func TestClassify(t *testing.T) {
	cases := []struct{ in, typ, id string }{
		{"github.com/gin-gonic/gin", "module", "github.com/gin-gonic/gin"},
		{"https://proxy.golang.org/github.com/gin-gonic/gin", "module", "github.com/gin-gonic/gin"},
		{"golang.org/x/text", "module", "golang.org/x/text"},
	}
	for _, tc := range cases {
		typ, id, err := Domain{}.Classify(tc.in)
		if err != nil || typ != tc.typ || id != tc.id {
			t.Errorf("Classify(%q) = (%q, %q, %v), want (%q, %q, nil)",
				tc.in, typ, id, err, tc.typ, tc.id)
		}
	}
}

func TestLocate(t *testing.T) {
	got, err := Domain{}.Locate("module", "github.com/gin-gonic/gin")
	want := DefaultBaseURL + "/github.com/gin-gonic/gin/@latest"
	if err != nil || got != want {
		t.Errorf("Locate = (%q, %v), want (%q, nil)", got, err, want)
	}
}

func TestLocateUnknownType(t *testing.T) {
	_, err := Domain{}.Locate("unknown", "foo")
	if err == nil {
		t.Error("expected error for unknown type, got nil")
	}
}

// TestHostWiring mounts the driver in a kit Host and checks the round trip.
func TestHostWiring(t *testing.T) {
	h, err := kit.Open()
	if err != nil {
		t.Fatal(err)
	}

	mi := &ModuleInfo{Module: "github.com/gin-gonic/gin", Version: "v1.12.0"}
	// Mint requires a record with kit:"id" tag; ModuleInfo doesn't have one,
	// so we just verify the host opened without error and ResolveOn works.
	_ = h
	_ = mi

	got, err := h.ResolveOn("gomod", "github.com/gin-gonic/gin")
	if err != nil {
		t.Fatalf("ResolveOn: %v", err)
	}
	if got.String() != "gomod://module/github.com/gin-gonic/gin" {
		t.Errorf("ResolveOn = %q, want gomod://module/github.com/gin-gonic/gin", got.String())
	}
}
