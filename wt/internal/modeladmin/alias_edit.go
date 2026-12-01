package modeladmin

import (
	"errors"
	"fmt"
	"slices"

	"github.com/ohanaverse/local-ai-setup/wt/internal/config"
)

// AliasEdit changes an alias's targets from what the registry holds when the
// writer runs it: cfg is the registry as the caller holds it (the locked
// document when the writer calls it), id the alias being edited (so an edit
// words its own errors), cur the alias's stored targets with every omitted
// order filled with its 1-based position. It returns the whole new list. The
// writer may call it up to three times (config.UpdateRegistry), so it must be
// pure: no prompt, no write, no state kept between calls.
type AliasEdit func(cfg *config.Config, id string, cur []config.AliasTarget) ([]config.AliasTarget, error)

// ResolveRequest is a copy of r with its Targets filled, for the callers that
// need them before the write (a plan, a diff) and for the writer over the
// document it holds under the lock. Edit, KeepTargets and Approved are left as
// they were, so the writer resolves again over its own document.
//
//   - KeepTargets: as KeepStoredTargets.
//   - Edit: the alias's stored targets (with KeepStoredTargets' refusals: a
//     missing alias, a redirect, targets that cannot be trusted) passed through
//     Edit; then, when Approved is set and the result differs from it by
//     (model, effective order), the alias changed since the person approved
//     the list and the request is refused.
//   - neither: r unchanged.
//
// KeepTargets together with Edit is an error. r's own Targets are never read
// for an Edit request, and r is not changed.
func ResolveRequest(cfg *config.Config, r AliasRequest) (AliasRequest, error) {
	switch {
	case r.KeepTargets && r.Edit != nil:
		return r, errors.New("AliasRequest: KeepTargets and Edit are exclusive")
	case r.KeepTargets:
		return KeepStoredTargets(cfg, r)
	case r.Edit == nil:
		return r, nil
	}
	kept, err := KeepStoredTargets(cfg, r)
	if err != nil {
		return r, err
	}
	cur := slices.Clone(kept.Targets)
	for i := range cur {
		if cur[i].Order < 1 {
			cur[i].Order = i + 1
		}
	}
	targets, err := r.Edit(cfg, r.ID, cur)
	if err != nil {
		return r, err
	}
	if r.Approved != nil && !slices.Equal(effectiveTargets(targets), effectiveTargets(r.Approved)) {
		return r, fmt.Errorf("alias %s changed since the diff was made; nothing was changed", r.ID)
	}
	r.Targets = targets
	return r, nil
}
