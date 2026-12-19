package ir

import "github.com/davidseegert/if-lang/pkg/tagreg"

// TagsEnabled resolves the project's `$ _tags` setting (default true).
func (p *GameProject) TagsEnabled() bool {
	if p == nil {
		return true
	}
	if v, ok := p.Config["_tags"]; ok {
		return tagreg.BoolValue(v, true)
	}
	return true
}
