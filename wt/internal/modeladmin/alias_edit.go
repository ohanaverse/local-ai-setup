package modeladmin

import (
	"errors"
	"fmt"
	"slices"

	"github.com/ohanaverse/local-ai-setup/wt/internal/config"
	"github.com/ohanaverse/local-ai-setup/wt/internal/tomlw"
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

// writeRows is the target rows to write for r over d, the document the writer
// holds. A plain request writes its targets as given (targetRows). An Edit
// request's targets come from the stored list with every omitted order filled
// in (the reader gives an omitted order its position, so cfg cannot tell the
// file's spelling: d's own rows are read), and writing them as given would
// add an order key to each row the edit never touched. A row keeps its stored
// spelling (no order key) when the file stores that model without one and its
// order is its position in the new list, which is what an omitted order reads
// as.
func (r AliasRequest) writeRows(d *config.RegistryDoc) []map[string]any {
	rows := r.targetRows()
	if r.Edit == nil {
		return rows
	}
	bare := map[string]bool{}
	for _, a := range d.Aliases() {
		if id, _ := a.Get("id"); id != r.ID {
			continue
		}
		v, _ := a.Get("targets")
		list, _ := v.([]any)
		for _, e := range list {
			row, ok := e.(*tomlw.Table)
			if !ok {
				continue
			}
			model, _ := row.Get("model")
			if m, ok := model.(string); ok && !row.Has("order") {
				bare[m] = true
			}
		}
	}
	for i, t := range r.Targets {
		if t.Order == i+1 && bare[t.Model] {
			delete(rows[i], "order")
		}
	}
	return rows
}

// editIsNoOp reports whether r is an Edit request whose result the alias in
// cfg already holds (by model and effective order), so the targets are left
// as the file spells them, as a window-only request leaves them.
func (r AliasRequest) editIsNoOp(cfg *config.Config) bool {
	return r.Edit != nil && AliasTargetsEqual(cfg, r.ID, r.Targets)
}
