package loginpath

import "strings"

// MergePath joins PATH lists: machine first, then user, then the entries of
// current that are not there yet. Every entry is expanded and trimmed; empty
// entries and duplicates are dropped. With fold, entries compare without
// case and without one trailing '\' or '/'. The first spelling is kept.
func MergePath(machine, user, current string, sep string, expand func(string) string, fold bool) string {
	var out []string
	seen := map[string]bool{}
	for _, list := range []string{machine, user, current} {
		for _, e := range strings.Split(list, sep) {
			if expand != nil {
				e = expand(e)
			}
			e = strings.TrimSpace(e)
			if e == "" {
				continue
			}
			key := e
			if fold {
				key = strings.ToLower(strings.TrimSuffix(strings.TrimSuffix(key, `\`), "/"))
			}
			if seen[key] {
				continue
			}
			seen[key] = true
			out = append(out, e)
		}
	}
	return strings.Join(out, sep)
}
