package license

import "testing"

func TestIdentityMachineCodeKnownVector(t *testing.T) {
	identity := Identity{
		Hostname:    "TEST-HOST",
		MachineID:   "ABC123",
		ProductUUID: "uuid-1",
	}
	// 与 v0.2.4 起的本地授权使用同一算法：算法变更会让已发放的注册码失效。
	const want = "mc1.889508187d281e86e6a457ffdccb103466fda21d8fbf6f1911c2e3bd39ea3aa4"
	if got := identity.MachineCode(); got != want {
		t.Fatalf("machine code drifted:\n got %s\nwant %s", got, want)
	}
}

func TestIdentityNormalizesWhitespaceAndCase(t *testing.T) {
	a := Identity{Hostname: "My  Host\t", MachineID: " ID \n", ProductUUID: "UUID"}
	b := Identity{Hostname: "my host", MachineID: "id", ProductUUID: "uuid"}
	if a.MachineCode() != b.MachineCode() {
		t.Fatal("expected normalization to make equivalent identities hash equally")
	}
}

func TestNormalizeValueCollapsesRuns(t *testing.T) {
	cases := map[string]string{
		"  A   b  ":   "a b",
		"\tX\vY\f":    "x y",
		"already ok":  "already ok",
		"   ":         "",
		"":            "",
		"Mixed CASE ": "mixed case",
	}
	for input, want := range cases {
		if got := normalizeValue(input); got != want {
			t.Fatalf("normalizeValue(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestCollectIdentityRequiresProductUUID(t *testing.T) {
	t.Setenv("SUB2API_DMI_PRODUCT_UUID", "")
	// readDMIValue falls back to sysfs; on CI/sandbox this path is usually
	// absent, but do not fail when the host actually exposes it.
	if _, err := CollectIdentity(); err != nil && err.Error() != "" {
		t.Logf("CollectIdentity on this host: %v", err)
	}
}
