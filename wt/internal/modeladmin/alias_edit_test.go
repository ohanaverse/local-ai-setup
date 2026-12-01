package modeladmin

import (
	"slices"
	"strings"
	"testing"

	"github.com/ohanaverse/local-ai-setup/wt/internal/config"
)

// editRegistry is aliasRegistry plus two aliases: alias/pair holds big and
// small (big stored without an order key, so the reader fills its position)
// and alias/main holds big alone. openrouter/unknown and openrouter/spare are
// in no alias.
const editRegistry = aliasRegistry + `
[[models]]
id = "openrouter/spare"
family = "f"
provider_id = "openrouter"
model_name = "org/spare"
tags = []

[[aliases]]
id = "alias/pair"
targets = [
    { model = "openrouter/big" },
    { model = "openrouter/small", order = 2 },
]

[[aliases]]
id = "alias/main"
targets = [
    { model = "openrouter/big", order = 1 },
]
`

// appendUnknown is an AliasEdit that adds openrouter/unknown at order 3 to
// whatever the alias holds when it runs, and records what it was given.
func appendUnknown(seenID *string, seenCur *[]config.AliasTarget) AliasEdit {
	return func(_ *config.Config, id string, cur []config.AliasTarget) ([]config.AliasTarget, error) {
		if seenID != nil {
			*seenID = id
		}
		if seenCur != nil {
			*seenCur = slices.Clone(cur)
		}
		return append(slices.Clone(cur), config.AliasTarget{Model: "openrouter/unknown", Order: 3}), nil
	}
}

// TestResolveRequestFillsTargetsAndKeepsTheEdit pins what ResolveRequest
// returns for an Edit request: a copy whose Targets are the edit's output and
// whose Edit is still set (the writer calls it again over its own document),
// the input untouched, and the edit handed the alias id and the stored targets
// with every omitted order filled with its position. A caller that planned
// from the copy and a writer that re-resolves must see the same shape.
func TestResolveRequestFillsTargetsAndKeepsTheEdit(t *testing.T) {
	scratchRegistry(t, editRegistry)
	var id string
	var cur []config.AliasTarget
	in := AliasRequest{ID: "alias/pair", Edit: appendUnknown(&id, &cur)}
	out, err := ResolveRequest(loadCfg(t), in)
	if err != nil {
		t.Fatal(err)
	}
	if out.Edit == nil {
		t.Error("the copy lost its Edit")
	}
	if want := targets("openrouter/big", 1, "openrouter/small", 2, "openrouter/unknown", 3); !slices.Equal(out.Targets, want) {
		t.Errorf("Targets = %v, want %v", out.Targets, want)
	}
	if in.Targets != nil {
		t.Errorf("the input was changed: Targets = %v", in.Targets)
	}
	if id != "alias/pair" {
		t.Errorf("the edit got id %q, want alias/pair", id)
	}
	if want := targets("openrouter/big", 1, "openrouter/small", 2); !slices.Equal(cur, want) {
		t.Errorf("the edit got cur %v, want %v (orders filled)", cur, want)
	}
}

// TestResolveRequestRefusesEditOnMissingOrRedirectAlias pins that an Edit
// stands on the stored targets as a window-only set does, so it refuses a
// missing alias and a redirect in KeepStoredTargets' words: an edit of
// targets that are not the alias's own would write another alias's list.
func TestResolveRequestRefusesEditOnMissingOrRedirectAlias(t *testing.T) {
	scratchRegistry(t, editRegistry+`
[[aliases]]
id = "alias/old"
redirect_to = "alias/main"
`)
	cfg := loadCfg(t)
	for _, id := range []string{"alias/nope", "alias/old"} {
		_, want := KeepStoredTargets(cfg, AliasRequest{ID: id})
		if want == nil {
			t.Fatalf("%s: KeepStoredTargets accepted it; the case proves nothing", id)
		}
		_, err := ResolveRequest(cfg, AliasRequest{ID: id, Edit: appendUnknown(nil, nil)})
		if err == nil || err.Error() != want.Error() {
			t.Errorf("%s: err = %v, want %v", id, err, want)
		}
	}
}

// TestResolveRequestRefusesKeepTargetsWithEdit pins that the two ways of
// taking targets from the store are exclusive: both set would leave it
// unclear which one the request means.
func TestResolveRequestRefusesKeepTargetsWithEdit(t *testing.T) {
	scratchRegistry(t, editRegistry)
	_, err := ResolveRequest(loadCfg(t), AliasRequest{ID: "alias/pair", KeepTargets: true, Edit: appendUnknown(nil, nil)})
	if err == nil || !strings.Contains(err.Error(), "KeepTargets and Edit are exclusive") {
		t.Fatalf("err = %v", err)
	}
}

// TestResolveRequestKeepTargetsAndPlainRequests pins the two cases that need
// no edit: KeepTargets is answered as KeepStoredTargets does, and a request
// with neither comes back unchanged.
func TestResolveRequestKeepTargetsAndPlainRequests(t *testing.T) {
	scratchRegistry(t, editRegistry)
	cfg := loadCfg(t)
	got, err := ResolveRequest(cfg, AliasRequest{ID: "alias/main", KeepTargets: true})
	want, _ := KeepStoredTargets(cfg, AliasRequest{ID: "alias/main", KeepTargets: true})
	if err != nil || !got.KeepTargets || !slices.Equal(got.Targets, want.Targets) {
		t.Errorf("KeepTargets: got %v, %v; want targets %v", got, err, want.Targets)
	}
	plain := AliasRequest{ID: "alias/main", Targets: targets("openrouter/small", 1)}
	got, err = ResolveRequest(cfg, plain)
	if err != nil || !slices.Equal(got.Targets, plain.Targets) || got.Edit != nil || got.KeepTargets {
		t.Errorf("plain: got %v, %v", got, err)
	}
}

// TestResolveRequestApprovedMismatch pins the approval re-check: an Approved
// list equal to the edit's result (by model and effective order) passes, and a
// list that differs in one target is refused, since what the person approved
// is no longer what the edit would write.
func TestResolveRequestApprovedMismatch(t *testing.T) {
	scratchRegistry(t, editRegistry)
	cfg := loadCfg(t)
	same := targets("openrouter/unknown", 3, "openrouter/big", 1, "openrouter/small", 2)
	if _, err := ResolveRequest(cfg, AliasRequest{ID: "alias/pair", Edit: appendUnknown(nil, nil), Approved: same}); err != nil {
		t.Errorf("an equal Approved was refused: %v", err)
	}
	other := targets("openrouter/big", 1, "openrouter/small", 2, "openrouter/spare", 3)
	_, err := ResolveRequest(cfg, AliasRequest{ID: "alias/pair", Edit: appendUnknown(nil, nil), Approved: other})
	want := "alias alias/pair changed since the diff was made; nothing was changed"
	if err == nil || err.Error() != want {
		t.Errorf("err = %v, want %q", err, want)
	}
}

// TestSetAliasAppliesEditUnderTheLock pins that the edit runs over the
// document the writer holds: another program drops small after the request is
// built, and the write keeps that change and adds only the edit's target,
// never restoring small from the caller's earlier read.
func TestSetAliasAppliesEditUnderTheLock(t *testing.T) {
	scratchRegistry(t, editRegistry)
	req := AliasRequest{ID: "alias/pair", Edit: appendUnknown(nil, nil)}
	if _, err := SetAlias(AliasRequest{ID: "alias/pair", Targets: targets("openrouter/big", 1)}); err != nil {
		t.Fatal(err)
	}
	if changed, err := SetAlias(req); err != nil || !changed {
		t.Fatalf("SetAlias = %v, %v", changed, err)
	}
	a, _ := loadCfg(t).AliasByID("alias/pair")
	if want := targets("openrouter/big", 1, "openrouter/unknown", 3); !slices.Equal(a.Targets, want) {
		t.Fatalf("stored targets = %v, want %v", a.Targets, want)
	}
}

// TestSetAliasRefusesAnApprovedListTheLockDoesNotProduce pins that a person's
// approval binds the write: the list approved was computed before another
// program changed the alias, so the edit under the lock gives a different list
// and the write refuses and leaves the registry as it was.
func TestSetAliasRefusesAnApprovedListTheLockDoesNotProduce(t *testing.T) {
	path := scratchRegistry(t, editRegistry)
	edit := appendUnknown(nil, nil)
	approved, err := edit(nil, "alias/pair", targets("openrouter/big", 1, "openrouter/small", 2))
	if err != nil {
		t.Fatal(err)
	}
	req := AliasRequest{ID: "alias/pair", Edit: edit, Approved: approved}
	if _, err := SetAlias(AliasRequest{ID: "alias/pair", Targets: targets("openrouter/big", 1)}); err != nil {
		t.Fatal(err)
	}
	before := read(t, path)
	if _, err := SetAlias(req); err == nil || !strings.Contains(err.Error(), "changed since the diff was made") {
		t.Fatalf("SetAlias = %v", err)
	}
	if read(t, path) != before {
		t.Error("the registry changed")
	}
}

// TestPlanAliasesUsesEdit pins that a dry run resolves an Edit request like
// the write does: it reports the alias as changed and writes nothing.
func TestPlanAliasesUsesEdit(t *testing.T) {
	path := scratchRegistry(t, editRegistry)
	before := read(t, path)
	changed, err := PlanAliases([]AliasRequest{{ID: "alias/pair", Edit: appendUnknown(nil, nil)}})
	if err != nil || !slices.Equal(changed, []string{"alias/pair"}) {
		t.Fatalf("PlanAliases = %v, %v", changed, err)
	}
	if read(t, path) != before {
		t.Error("the plan wrote the registry")
	}
}

// TestSetAliasNoOpEditWritesNothing pins that an Edit returning what the
// alias already holds changes nothing: alias/pair is stored with an omitted
// order on its first target, the edit hands back the filled list, and the
// write must report no change and leave the file's bytes alone (the tab says
// "no change" and skips the LiteLLM sync only if this is false).
func TestSetAliasNoOpEditWritesNothing(t *testing.T) {
	path := scratchRegistry(t, editRegistry)
	before := read(t, path)
	noop := func(_ *config.Config, _ string, cur []config.AliasTarget) ([]config.AliasTarget, error) {
		return cur, nil
	}
	changed, err := SetAlias(AliasRequest{ID: "alias/pair", Edit: noop})
	if err != nil || changed {
		t.Fatalf("SetAlias = %v, %v; want no change", changed, err)
	}
	if read(t, path) != before {
		t.Errorf("the file changed:\n%s", read(t, path))
	}
}

// TestSetAliasEditKeepsTheSpellingOfUntouchedTargets pins that a real edit
// adds an order key only where the effective order needs one: big is stored
// without an order and stays so when small is dropped and unknown appended
// after it, while the new target gets its explicit order. The file otherwise
// gains an order key on every row an edit never touched.
func TestSetAliasEditKeepsTheSpellingOfUntouchedTargets(t *testing.T) {
	path := scratchRegistry(t, editRegistry)
	edit := func(_ *config.Config, _ string, cur []config.AliasTarget) ([]config.AliasTarget, error) {
		return []config.AliasTarget{cur[0], {Model: "openrouter/unknown", Order: 2}}, nil
	}
	if changed, err := SetAlias(AliasRequest{ID: "alias/pair", Edit: edit}); err != nil || !changed {
		t.Fatalf("SetAlias = %v, %v", changed, err)
	}
	want := "id = \"alias/pair\"\ntargets = [\n    { model = \"openrouter/big\" },\n    { model = \"openrouter/unknown\", order = 2 },\n]\n"
	if !strings.Contains(read(t, path), want) {
		t.Fatalf("registry lacks\n%s\nfile:\n%s", want, read(t, path))
	}
	a, _ := loadCfg(t).AliasByID("alias/pair")
	if !slices.Equal(effectiveTargets(a.Targets), targets("openrouter/big", 1, "openrouter/unknown", 2)) {
		t.Errorf("stored targets = %v", a.Targets)
	}
}
