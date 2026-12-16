package launcher

import (
	"context"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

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
	// Group: a routing group (auto/<model>, group/<id>), which ixio's own
	// gateway splits across the providers it names: it runs on this
	// computer, and has no provider of its own to copy to a sandbox.
	Group bool
	// Now: the agent's settings of ixio's are on it now
	Now bool
}

// RemoteRefusal says why the model can't start in a sandbox on another
// computer, "" when it can: a sign-in and a routing group both stay with the
// gateway on this one.
func (m ModelRow) RemoteRefusal() string {
	switch {
	case m.Group:
		return m.Label + " is a routing group, which runs through this computer's gateway: pick one provider's model, or This computer or Docker"
	case m.Account:
		return m.Label + " is on a sign-in, which stays on this computer: pick another model, or This computer or Docker"
	}
	return ""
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
		// what comes before the slash of a routing group's ref (auto/…,
		// group/…) is not a provider
		group := provider.IsGroupRef(m.Ref)
		if group {
			pid = ""
		}
		p := byID[pid]
		name := p.Name
		if name == "" {
			name = m.Group
		}
		out = append(out, ModelRow{
			Ref: m.Ref, Value: m.Value, Label: m.Label, ProviderID: pid, ProviderName: name,
			Added: true, Account: p.Account != nil, Group: group, Now: m.Now,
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
		if len(picks) == 0 && !p.ServesNone() {
			// nothing is exposed because every model it served left its list a
			// short while ago and it waits for one to come back: one pick now
			// would end that wait with a provider of this one model
			return false, fmt.Errorf("%s is waiting for the models it served to come back to its list: try again in a while, or pick with `ixio provider models %s`", p.Name, pid)
		}
	}
	if !slices.Contains(picks, id) {
		picks = append(picks, id)
	}
	p.Models, p.NoModels, p.BestInFamily, p.FreeOnly = picks, false, false, false
	// SavePicks, as `ixio provider models` and the screen's ticks save them:
	// the picks are kept with the list they were picked from
	if err := provider.SavePicks(*p); err != nil {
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

// Find is the model of agentID that name means: one served now by its
// catalog ref, the agent's own spelling of it or its label, else one of a
// provider's whole list by its ref. serve says it is the last: magpie doesn't
// serve it yet, and Serve makes it so. Find changes no pick, but asks a
// provider that never was asked for its list: in a new sandbox only its key
// is there, and every model of it was one ixio doesn't serve.
func Find(agentID, name string) (row ModelRow, serve bool, err error) {
	row, serve, found, err := find(agentID, name)
	if err != nil || found {
		return row, serve, err
	}
	asked, err := askFirstList(name)
	if err != nil {
		return ModelRow{}, false, err
	}
	if asked {
		if row, serve, found, err = find(agentID, name); err != nil || found {
			return row, serve, err
		}
	}
	return ModelRow{}, false, fmt.Errorf("%s isn't a model ixio serves: `ixio models` lists them", name)
}

// firstListWait is how long a provider's first list is waited for.
const firstListWait = 20 * time.Second

// askFirstList asks the provider that ref names for its model list when it
// never was asked, and says whether it answered one.
func askFirstList(ref string) (bool, error) {
	pid, id := SplitRef(ref)
	if pid == "" || id == "" {
		return false, nil
	}
	p, err := provider.Find(pid)
	if err != nil || p.Off || p.Account != nil || p.ListsOff() {
		return false, nil
	}
	if _, had := p.Listed(); had {
		return false, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), firstListWait)
	defer cancel()
	if _, err := p.Fetch(ctx); err != nil {
		return false, fmt.Errorf("asking %s for its models: %w", p.Name, err)
	}
	return true, nil
}

// find is Find over the lists there are now.
func find(agentID, name string) (row ModelRow, serve, found bool, err error) {
	have, err := Models(agentID)
	if err != nil {
		return ModelRow{}, false, false, err
	}
	for _, by := range []func(ModelRow) string{
		func(m ModelRow) string { return m.Ref },
		func(m ModelRow) string { return m.Value },
		func(m ModelRow) string { return m.Label },
	} {
		for _, m := range have {
			if strings.EqualFold(by(m), name) {
				return m, false, true, nil
			}
		}
	}
	for _, m := range Catalogue(have) {
		if strings.EqualFold(m.Ref, name) {
			return m, true, true, nil
		}
	}
	return ModelRow{}, false, false, nil
}

// Serve adds a model of a provider's whole list (Find's, with serve) to what
// magpie serves, as `ixio provider models <provider> +<model>` does, and
// answers it as agentID has it now.
func Serve(agentID string, m ModelRow) (ModelRow, error) {
	if _, err := Expose(m.Ref); err != nil {
		return ModelRow{}, err
	}
	again, err := Models(agentID)
	if err != nil {
		return ModelRow{}, err
	}
	for _, a := range again {
		if a.Ref == m.Ref {
			return a, nil
		}
	}
	return ModelRow{}, fmt.Errorf("%s is added to %s's models, but %s doesn't list it", m.Ref, m.ProviderName, agent.LaunchName(agentID))
}

// Resolve is Find, and Serve for a model that isn't served yet. added says
// the last happened.
func Resolve(agentID, name string) (row ModelRow, added bool, err error) {
	row, serve, err := Find(agentID, name)
	if err != nil || !serve {
		return row, false, err
	}
	row, err = Serve(agentID, row)
	if err != nil {
		return ModelRow{}, false, err
	}
	return row, true, nil
}
