package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/ohanaverse/local-ai-setup/wt/internal/modelapi"
	"github.com/ohanaverse/local-ai-setup/wt/internal/spend"
)

const (
	usageSample            = "../../../docs/contracts/usage-report.sample.json"
	usageUnavailableSample = "../../../docs/contracts/usage-report.unavailable.sample.json"
)

// checkUsageFixture compares got with the fixture at path byte for byte,
// writing it first when UPDATE_GOLDEN is set.
func checkUsageFixture(t *testing.T, path, got string) {
	t.Helper()
	if os.Getenv("UPDATE_GOLDEN") != "" {
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if want := mustRead(t, path); got != want {
		t.Errorf("%s differs from `wt-model usage --json`; got:\n%s", path, got)
	}
}

// TestUsageJSONMatchesFixture pins `wt-model usage --json` against
// docs/contracts/usage-report.sample.json byte for byte, over a scratch
// registry and a pinned clock: the document is the wire modelapi.UsageReport
// verbatim, so a key added or renamed fails here until the fixture follows
// (style guide J3). UPDATE_GOLDEN=1 regenerates it.
func TestUsageJSONMatchesFixture(t *testing.T) {
	h, _ := usageHost(t, usageRegistry, usageRows(), nil)
	out, errOut, err := execWTModel(t, h, "usage", "--json", "--since", "1h")
	if err != nil || errOut != "" {
		t.Fatalf("usage --json = %v, stderr %q", err, errOut)
	}
	checkUsageFixture(t, usageSample, out)
}

// TestUsageUnavailableFixture pins the document of a report whose usage could
// not be read: status unavailable with its reason, the chains still listed,
// models [].
func TestUsageUnavailableFixture(t *testing.T) {
	h, _ := usageHost(t, usageRegistry, nil, fmt.Errorf("%w: psql exited 2", spend.ErrQuery))
	out, _, err := execWTModel(t, h, "usage", "--json", "--since", "1h")
	if err == nil {
		t.Fatal("want exit 1 for unreadable usage")
	}
	checkUsageFixture(t, usageUnavailableSample, out)
}

// TestUsageFixturesDecodeStrictly pins both fixtures against the wire type:
// every key is one modelapi.UsageReport knows (DisallowUnknownFields), the
// lists are present, and the unavailable one carries a reason.
func TestUsageFixturesDecodeStrictly(t *testing.T) {
	for _, c := range []struct{ path, status string }{
		{usageSample, modelapi.UsageStatusOK},
		{usageUnavailableSample, modelapi.UsageUnavailable},
	} {
		dec := json.NewDecoder(strings.NewReader(mustRead(t, c.path)))
		dec.DisallowUnknownFields()
		var rep modelapi.UsageReport
		if err := dec.Decode(&rep); err != nil {
			t.Fatalf("%s: %v", c.path, err)
		}
		if rep.Version != modelapi.UsageVersion || rep.UsageStatus != c.status || rep.Aliases == nil || rep.Models == nil {
			t.Errorf("%s: decoded %+v, want version %d, status %s and both lists", c.path, rep, modelapi.UsageVersion, c.status)
		}
		if c.status != modelapi.UsageStatusOK && rep.UsageReason == "" {
			t.Errorf("%s: no usage_reason", c.path)
		}
		var buf bytes.Buffer
		if err := writeIndentedJSON(&buf, rep); err != nil || buf.String() != mustRead(t, c.path) {
			t.Errorf("%s is not the canonical two-space encoding of its own decode", c.path)
		}
	}
}
