package ir

import (
	"strconv"
	"strings"
)

// Display-name helpers shared by the compiled backends.
//
// Rooms and objects may declare $ _name "...". When unset or empty, the
// fallback is the humanized canonical identifier. Names are presentation
// metadata only.

func CleanDeclaredName(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if unq, err := strconv.Unquote(raw); err == nil {
		return unq
	}
	return raw
}

func HumanizeIdentifier(ref string) string {
	ref = strings.TrimSpace(ref)
	if at := strings.LastIndex(ref, "@"); at >= 0 {
		ref = ref[at+1:]
	}
	ref = strings.TrimSuffix(ref, ".if")
	ref = strings.TrimPrefix(ref, "#")
	ref = strings.TrimPrefix(ref, "@")
	return strings.ReplaceAll(ref, "_", " ")
}

func (p *GameProject) findRoomByName(name string) *RoomDef {
	if p == nil {
		return nil
	}
	clean := strings.TrimSuffix(strings.TrimPrefix(strings.TrimSpace(name), "#"), ".if")
	if r := p.Rooms[clean]; r != nil {
		return r
	}
	want := strings.ToLower(NormalizeNFC(clean))
	for _, rn := range p.RoomOrder {
		if strings.ToLower(NormalizeNFC(rn)) == want {
			return p.Rooms[rn]
		}
	}
	return nil
}

func (p *GameProject) findObjectDef(roomName, objName string) *ObjectDef {
	if p == nil {
		return nil
	}
	clean := strings.TrimSpace(objName)
	if clean == "" {
		return nil
	}
	if r := p.findRoomByName(roomName); r != nil {
		if o := findObjectInDefs(r.Objects, clean); o != nil {
			return o
		}
	}
	for _, key := range p.GlobalObjOrder {
		if o := p.GlobalObjects[key]; o != nil && objectMatchesRefDef(o, clean) {
			return o
		}
	}
	return nil
}

func (p *GameProject) objectDeclaredName(obj *ObjectDef, roomName string, visited map[string]bool) (string, bool) {
	if obj == nil {
		return "", false
	}
	if v, ok := obj.Variables["_name"]; ok {
		if name := CleanDeclaredName(v); name != "" {
			return name, true
		}
	}
	if obj.Parent == "" || len(visited) >= 32 {
		return "", false
	}
	// IR loader wires empty Parent to _object when _object is defined, so
	// explicit and implicit inheritance share this walk.
	parentName := strings.TrimPrefix(obj.Parent, "@")
	key := strings.ToLower(NormalizeNFC(parentName))
	if visited[key] {
		return "", false
	}
	visited[key] = true
	var parent *ObjectDef
	if roomName != "" {
		if r := p.findRoomByName(roomName); r != nil {
			parent = findObjectInDefs(r.Objects, parentName)
		}
	}
	if parent == nil {
		parent = p.findObjectDef("", parentName)
	}
	if parent == nil {
		return "", false
	}
	return p.objectDeclaredName(parent, roomName, visited)
}

func (p *GameProject) ObjectDisplayName(roomName string, obj *ObjectDef) string {
	if obj == nil {
		return ""
	}
	visited := map[string]bool{strings.ToLower(NormalizeNFC(obj.Name)): true}
	if name, ok := p.objectDeclaredName(obj, roomName, visited); ok {
		return name
	}
	if strings.EqualFold(obj.Name, "_player") {
		return ""
	}
	return HumanizeIdentifier(obj.Name)
}

func (p *GameProject) ObjectDisplayNameByName(roomName, objName string) string {
	if obj := p.findObjectDef(roomName, objName); obj != nil {
		return p.ObjectDisplayName(roomName, obj)
	}
	return HumanizeIdentifier(objName)
}

func (p *GameProject) RoomDisplayName(roomName string) string {
	clean := strings.TrimSuffix(strings.TrimPrefix(strings.TrimSpace(roomName), "#"), ".if")
	if r := p.findRoomByName(clean); r != nil {
		if v, ok := r.Variables["_name"]; ok {
			if name := CleanDeclaredName(v); name != "" {
				return name
			}
		}
		return HumanizeIdentifier(r.Name)
	}
	return HumanizeIdentifier(clean)
}
