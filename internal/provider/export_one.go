package provider

import "encoding/json"

// ExportFor is a providers.json holding only the providers ids name, keys
// included, for an ixio started on another computer (a sandbox) to read:
// what the user has connected beside them stays on this one.
func ExportFor(ids ...string) ([]byte, error) {
	var f file
	for _, id := range ids {
		p, err := Find(id)
		if err != nil {
			return nil, err
		}
		f.Providers = append(f.Providers, *p)
	}
	return json.MarshalIndent(f, "", "  ")
}
