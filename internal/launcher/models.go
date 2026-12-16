package launcher

import (
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/provider"
)

// ModelRow is a model the Model step shows.
type ModelRow struct {
	Ref          string // the catalog model: provider id, then the model's id there
	Value        string // what the agent's model field is set to; "" until magpie serves it to the agent
	Label        string
	ProviderID   string
	ProviderName string
	// Added: magpie serves it to agents already. A model of a provider's
	// whole catalogue that isn't is added when it is picked, as
	// `ixio provider models <provider> +<model>` adds it.
	Added bool
	// Account: it is served on a sign-in (a Claude or ChatGPT account),
	// which stays on this computer: a sandbox beyond it has no such model.
	Account bool
	// Now: the agent's settings of ixio's are on it now
	Now bool
}

// homeDir is the user's home folder.
func homeDir() string {
	h, _ := os.UserHomeDir()
	return h
}

// SplitRef is the provider id and the model id a catalog ref names.
func SplitRef(ref string) (providerID, model string) {
	providerID, model, _ = strings.Cut(ref, "/")
	return providerID, model
}

// Models are the models magpie serves agentID, from the providers and
// sign-ins connected, in the order the agent's own picker lists them.
func Models(agentID string) ([]ModelRow, error) {
	lms, err := agent.LaunchModels(agentID, homeDir())
	if err != nil {
		return nil, err
	}
	byID := map[string]provider.Provider{}
	for _, p := range provider.All() {
		byID[p.ID] = p
	}
	out := make([]ModelRow, 0, len(lms))
	for _, m := range lms {
		pid, _ := SplitRef(m.Ref)
		p := byID[pid]
		name := p.Name
		if name == "" {
			name = m.Group
		}
		out = append(out, ModelRow{
			Ref: m.Ref, Value: m.Value, Label: m.Label, ProviderID: pid, ProviderName: name,
			Added: true, Account: p.Account != nil, Now: m.Now,
		})
	}
	return out, nil
}

// Catalogue is the models of the connected providers' whole lists that have
// is without: OpenRouter lists hundreds, and serves agents a few until more
// are picked. They are what a search of the Model step finds beyond have.
func Catalogue(have []ModelRow) []ModelRow {
	seen := make(map[string]bool, len(have))
	for _, m := range have {
		seen[m.Ref] = true
	}
	var out []ModelRow
	for _, p := range provider.All() {
		// an account's list is what its agent can see: nothing to add
		if p.Off || p.Account != nil {
			continue
		}
		for _, m := range p.Available() {
			ref := p.ID + "/" + m.ID
			if seen[ref] {
				continue
			}
			label := m.Name
			if label == "" {
				label = m.ID
			}
			out = append(out, ModelRow{Ref: ref, Label: label, ProviderID: p.ID, ProviderName: p.Name})
		}
	}
	return out
}

// Expose makes magpie serve the catalog model ref to agents, which
// `ixio provider models <provider> +<model>` does; it reports whether it
// changed the provider's picks.
func Expose(ref string) (bool, error) {
	pid, id := SplitRef(ref)
	if pid == "" || id == "" {
		return false, fmt.Errorf("%q isn't a model: it is <provider>/<model>", ref)
	}
	p, err := provider.Find(pid)
	if err != nil {
		return false, err
	}
	listed := false
	for _, m := range p.Available() {
		if m.ID == id {
			listed = true
			break
		}
	}
	if !listed {
		return false, fmt.Errorf("%s doesn't list %s: `ixio provider models %s` asks it again", p.Name, id, pid)
	}
	for _, m := range p.Exposed() {
		if m.ID == id {
			return false, nil
		}
	}
	before := *p
	picks := slices.Clone(p.Models)
	if len(picks) == 0 {
		// no picks yet: the change is to the models exposed by default
		for _, m := range p.Exposed() {
			picks = append(picks, m.ID)
		}
	}
	if !slices.Contains(picks, id) {
		picks = append(picks, id)
	}
	p.Models, p.NoModels, p.BestInFamily, p.FreeOnly = picks, false, false, false
	if err := provider.Save(*p); err != nil {
		return false, err
	}
	saved := *p
	if q, err := provider.Find(pid); err == nil {
		saved = *q
	}
	if _, err := provider.JoinPicks(saved, &before); err != nil {
		return true, err
	}
	return true, nil
}

// Resolve is the model of agentID that name means: one served now by its
// catalog ref, the agent's own spelling of it or its label, else one of a
// provider's whole list by its ref, which is added to what magpie serves.
// added says the last happened.
func Resolve(agentID, name string) (row ModelRow, added bool, err error) {
	have, err := Models(agentID)
	if err != nil {
		return ModelRow{}, false, err
	}
	for _, by := range []func(ModelRow) string{
		func(m ModelRow) string { return m.Ref },
		func(m ModelRow) string { return m.Value },
		func(m ModelRow) string { return m.Label },
	} {
		for _, m := range have {
			if strings.EqualFold(by(m), name) {
				return m, false, nil
			}
		}
	}
	for _, m := range Catalogue(have) {
		if strings.EqualFold(m.Ref, name) {
			if _, err := Expose(m.Ref); err != nil {
				return ModelRow{}, false, err
			}
			again, err := Models(agentID)
			if err != nil {
				return ModelRow{}, false, err
			}
			for _, a := range again {
				if a.Ref == m.Ref {
					return a, true, nil
				}
			}
			return ModelRow{}, false, fmt.Errorf("%s is added to %s's models, but %s doesn't list it", m.Ref, m.ProviderName, agent.LaunchName(agentID))
		}
	}
	return ModelRow{}, false, fmt.Errorf("%s isn't a model ixio serves: `ixio models` lists them", name)
}
