package engine

import (
	"strconv"
	"strings"
)

// Display-name resolution for rooms and objects.
//
// Authored definitions may declare $ _name "..." in a room or object.
// When unset (or empty), the humanized canonical identifier is used.
// Names are display-only metadata: they are never persisted as game state
// and never affect parsing, matching, or save keys.

const maxNameInheritanceDepth = 32

func cleanDeclaredName(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if unq, err := strconv.Unquote(raw); err == nil {
		return unq
	}
	return raw
}

func humanizeIdentifier(ref string) string {
	ref = strings.TrimSpace(ref)
	if at := strings.LastIndex(ref, "@"); at >= 0 {
		ref = ref[at+1:]
	}
	ref = strings.TrimSuffix(ref, ".if")
	ref = strings.TrimPrefix(ref, "#")
	ref = strings.TrimPrefix(ref, "@")
	return strings.ReplaceAll(ref, "_", " ")
}

func (e *Engine) objectDeclaredName(obj object, roomRef string, visited map[string]bool) (string, bool) {
	if v, ok := obj.Variables["_name"]; ok {
		if name := cleanDeclaredName(v); name != "" {
			return name, true
		}
	}
	canon := strings.TrimPrefix(obj.Name, "@")
	parentName, _ := effectiveObjectParent(obj.Name, obj.Parent)
	if parentName == "" || len(visited) >= maxNameInheritanceDepth {
		return "", false
	}
	parentName = strings.TrimPrefix(parentName, "@")
	key := strings.ToLower(parentName)
	if visited[key] {
		return "", false
	}
	visited[key] = true
	var parent object
	if roomRef != "" {
		if p, ok := e.getLocalObjectInRoom(roomRef, parentName); ok {
			parent = p
		}
	}
	if parent.Name == "" {
		if p, _, ok := e.loadGlobalObjectDef(parentName); ok {
			parent = p
		}
	}
	if parent.Name == "" {
		return "", false
	}
	if name, ok := e.objectDeclaredName(parent, roomRef, visited); ok {
		return name, true
	}
	_ = canon
	return "", false
}

// displayNameForObjectRef resolves a display name for an object reference
// (@obj, @@obj, #room@obj) or bare object name. roomHint is used to prefer a
// room-local definition when one matches; otherwise globals are consulted.
func (e *Engine) displayNameForObjectRef(ref, roomHint string) string {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return ""
	}
	if strings.HasPrefix(ref, "#") {
		at := strings.LastIndex(ref, "@")
		if at < 0 || at == len(ref)-1 {
			return humanizeIdentifier(ref)
		}
		roomRef := strings.TrimSuffix(ref[:at], ".if")
		objName := ref[at+1:]
		if obj, ok := e.getLocalObjectInRoom(roomRef, objName); ok {
			visited := map[string]bool{strings.ToLower(strings.TrimPrefix(obj.Name, "@")): true}
			if name, ok := e.objectDeclaredName(obj, roomRef, visited); ok {
				return name
			}
			return humanizeIdentifier(obj.Name)
		}
		return humanizeIdentifier(objName)
	}

	globalOnly := strings.HasPrefix(ref, "@@")
	clean := strings.TrimPrefix(strings.TrimPrefix(ref, "@"), "@")
	if clean == "" {
		return ""
	}

	if !globalOnly && roomHint != "" {
		if obj, ok := e.getLocalObjectInRoom(roomHint, clean); ok {
			visited := map[string]bool{strings.ToLower(strings.TrimPrefix(obj.Name, "@")): true}
			if name, ok := e.objectDeclaredName(obj, roomHint, visited); ok {
				return name
			}
			return humanizeIdentifier(obj.Name)
		}
	}

	if obj, _, ok := e.loadGlobalObjectDef(clean); ok {
		visited := map[string]bool{strings.ToLower(strings.TrimPrefix(obj.Name, "@")): true}
		if name, ok := e.objectDeclaredName(obj, "", visited); ok {
			return name
		}
		return humanizeIdentifier(obj.Name)
	}
	return humanizeIdentifier(clean)
}

// displayNameForObjectBaseKey resolves a state base key (@obj / #room@obj).
func (e *Engine) displayNameForObjectBaseKey(baseKey string) string {
	baseKey = normalizeObjectBaseKey(baseKey)
	if strings.HasPrefix(baseKey, "#") {
		at := strings.LastIndex(baseKey, "@")
		if at >= 0 {
			roomRef := baseKey[:at]
			objName := baseKey[at+1:]
			if obj, ok := e.getLocalObjectInRoom(roomRef, objName); ok {
				visited := map[string]bool{strings.ToLower(strings.TrimPrefix(obj.Name, "@")): true}
				if name, ok := e.objectDeclaredName(obj, roomRef, visited); ok {
					return name
				}
				return humanizeIdentifier(obj.Name)
			}
			return humanizeIdentifier(objName)
		}
	}
	clean := strings.TrimLeft(baseKey, "@")
	if obj, _, ok := e.loadGlobalObjectDef(clean); ok {
		visited := map[string]bool{strings.ToLower(strings.TrimPrefix(obj.Name, "@")): true}
		if name, ok := e.objectDeclaredName(obj, "", visited); ok {
			return name
		}
		return humanizeIdentifier(obj.Name)
	}
	return humanizeIdentifier(clean)
}

// displayNameForRoomRef resolves a display name for a room reference (#room)
// or bare room name.
func (e *Engine) displayNameForRoomRef(roomRef string) string {
	roomRef = strings.TrimSpace(roomRef)
	if roomRef == "" {
		return ""
	}
	clean := strings.TrimSuffix(strings.TrimPrefix(roomRef, "#"), ".if")
	if clean == "" {
		return ""
	}
	ref := "#" + clean
	if room, ok := e.loadRoomAbstraction(ref, false); ok {
		if v, ok := room.Variables["_name"]; ok {
			if name := cleanDeclaredName(v); name != "" {
				return name
			}
		}
	}
	return humanizeIdentifier(clean)
}

func (e *Engine) currentRoomRefForDisplay() string {
	if rn := e.CurrentRoomName(); strings.TrimSpace(rn) != "" {
		return rn
	}
	if v, ok := e.readKeyValue(e.getCurrentFilePath(), "$_room"); ok {
		return v
	}
	return ""
}

func (e *Engine) currentRoomDisplayName() string {
	return e.displayNameForRoomRef(e.currentRoomRefForDisplay())
}

func (e *Engine) currentObjectDisplayName() string {
	obj := e.CurrentObjectName
	if strings.TrimSpace(obj) == "" {
		return ""
	}
	return e.displayNameForObjectRef(obj, e.CurrentRoomName())
}

// contextDisplayName implements $_name: object context wins, then room context.
// With neither context (e.g. global callbacks) it is empty; use $_room_name.
func (e *Engine) contextDisplayName() string {
	if strings.TrimSpace(e.CurrentObjectName) != "" {
		return e.currentObjectDisplayName()
	}
	if strings.TrimSpace(e.CurrentRoomName()) != "" {
		return e.displayNameForRoomRef(e.CurrentRoomName())
	}
	return ""
}

// resolveNameVariable handles $_name, $_room_name, $_object_name and explicit
// scoped forms such as @obj$_name, #room$_name, and #room@obj$_name.
func (e *Engine) resolveNameVariable(variableName string) (string, bool) {
	switch variableName {
	case "$_name":
		return strconv.Quote(e.contextDisplayName()), true
	case "$_room_name":
		return strconv.Quote(e.currentRoomDisplayName()), true
	case "$_object_name":
		return strconv.Quote(e.currentObjectDisplayName()), true
	}
	if !strings.HasSuffix(variableName, "$_name") {
		return "", false
	}
	prefix := strings.TrimSuffix(variableName, "$_name")
	if prefix == "" {
		return strconv.Quote(e.contextDisplayName()), true
	}
	if strings.HasPrefix(prefix, "#") {
		if at := strings.LastIndex(prefix, "@"); at >= 0 {
			roomRef := prefix[:at]
			objName := prefix[at+1:]
			return strconv.Quote(e.displayNameForObjectRef("#"+extractRoomName(roomRef)+"@"+objName, roomRef)), true
		}
		return strconv.Quote(e.displayNameForRoomRef(prefix)), true
	}
	if strings.HasPrefix(prefix, "@") {
		if strings.HasPrefix(prefix, "@@") {
			return strconv.Quote(e.displayNameForObjectRef(prefix, "")), true
		}
		return strconv.Quote(e.displayNameForObjectRef(prefix, e.CurrentRoomName())), true
	}
	return strconv.Quote(e.displayNameForObjectRef(prefix, e.CurrentRoomName())), true
}
