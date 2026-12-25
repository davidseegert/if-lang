package ir

import (
	"sort"
	"strings"
)

// InheritedVariableNames returns all persistent variable names declared on
// ancestors of obj along its < parent chain (excluding _location and _name),
// sorted deterministically.
func (p *GameProject) InheritedVariableNames(obj *ObjectDef) []string {
	if p == nil || obj == nil || obj.Parent == "" {
		return nil
	}
	seen := make(map[string]bool)
	visited := make(map[string]bool)
	var out []string
	curr := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(obj.Parent), "@"))
	for depth := 0; curr != "" && depth < 32; depth++ {
		if visited[curr] {
			break
		}
		visited[curr] = true
		pObj, ok := p.GlobalObjects[curr]
		if !ok || pObj == nil {
			break
		}
		for k := range pObj.Variables {
			if strings.EqualFold(k, "_location") || strings.EqualFold(k, "_name") {
				continue
			}
			if !seen[k] {
				seen[k] = true
				out = append(out, k)
			}
		}
		curr = strings.ToLower(strings.TrimPrefix(strings.TrimSpace(pObj.Parent), "@"))
	}
	sort.Strings(out)
	return out
}

// ImplicitObjectParent is the global template every object falls back to
// after its explicit < parent chain (unless it is _object itself).
const ImplicitObjectParent = "_object"

func isImplicitObjectParentDef(obj *ObjectDef) bool {
	if obj == nil {
		return false
	}
	return strings.EqualFold(strings.TrimPrefix(strings.TrimSpace(obj.Name), "@"), ImplicitObjectParent)
}

// applyImplicitObjectParent wires every object's empty Parent to _object when
// _object is defined. Because chains terminate at global templates with no
// Parent, this makes _object the final fallback for all objects (including
// explicit multi-level chains) without changing explicit Parent values.
func applyImplicitObjectParent(proj *GameProject) {
	if proj == nil {
		return
	}
	hasImplicit := false
	for _, obj := range proj.GlobalObjects {
		if isImplicitObjectParentDef(obj) {
			hasImplicit = true
			break
		}
	}
	if !hasImplicit {
		return
	}
	for _, key := range proj.GlobalObjOrder {
		obj := proj.GlobalObjects[key]
		if obj == nil || isImplicitObjectParentDef(obj) {
			continue
		}
		if strings.TrimSpace(obj.Parent) == "" {
			obj.Parent = ImplicitObjectParent
		}
	}
	for _, rn := range proj.RoomOrder {
		r := proj.Rooms[rn]
		if r == nil {
			continue
		}
		for i := range r.Objects {
			obj := &r.Objects[i]
			if isImplicitObjectParentDef(obj) {
				continue
			}
			if strings.TrimSpace(obj.Parent) == "" {
				obj.Parent = ImplicitObjectParent
			}
		}
	}
}
