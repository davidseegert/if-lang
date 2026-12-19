package ir

import "strings"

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
