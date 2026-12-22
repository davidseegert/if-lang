package engine

import "strings"

type objectDescriptionTarget struct {
	canonical string
	ctxRoom   string
	section   string
}

// interpretObjectSectionRaw sets the object's script context and executes its
// section exactly like bare-name object display. Context is left on the object
// for callers that wrap it with command callbacks.
func (e *Engine) interpretObjectSectionRaw(section, ctxRoom, objName string) {
	e.SetScriptContext(ctxRoom, objName)
	e.interpret(section)
	e.flowSignal = flowNone
}

// interpretObjectSection executes an object section and restores the previous
// script context afterwards (used by object_describe and auto descriptions).
func (e *Engine) interpretObjectSection(section, ctxRoom, objName string) {
	oldRoom := e.CurrentRoomName()
	oldObj := e.CurrentObjectName
	e.interpretObjectSectionRaw(section, ctxRoom, objName)
	e.SetScriptContext(oldRoom, oldObj)
}

// resolveObjectBase resolves an object reference (@obj, @@obj, #room@obj) to
// its canonical state base key (@obj for global objects, #room@obj for local).
func (e *Engine) resolveObjectBase(ref string) (string, bool) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return "", false
	}
	if strings.HasPrefix(ref, "#") {
		at := strings.LastIndex(ref, "@")
		if at <= 1 || at == len(ref)-1 {
			return "", false
		}
		roomRef := "#" + strings.TrimSuffix(extractRoomName(ref[:at]), ".if")
		objName := ref[at+1:]
		obj, ok := e.getLocalObjectInRoom(roomRef, objName)
		if !ok {
			return "", false
		}
		return roomRef + "@" + strings.TrimPrefix(obj.Name, "@"), true
	}

	globalOnly := strings.HasPrefix(ref, "@@")
	clean := strings.TrimPrefix(ref, "@")
	if globalOnly {
		clean = strings.TrimPrefix(clean, "@")
	}
	if clean == "" {
		return "", false
	}

	if !globalOnly {
		if cur := e.CurrentRoomName(); cur != "" {
			if obj, ok := e.getLocalObjectInRoom(cur, clean); ok {
				roomRef := "#" + strings.TrimSuffix(extractRoomName(cur), ".if")
				return roomRef + "@" + strings.TrimPrefix(obj.Name, "@"), true
			}
		}
	}
	if obj, _, ok := e.loadGlobalObjectDef(clean); ok {
		return "@" + strings.TrimPrefix(obj.Name, "@"), true
	}
	if !globalOnly {
		for _, rn := range e.getAllRoomNames() {
			roomRef := "#" + strings.TrimSuffix(rn, ".if")
			if obj, ok := e.getLocalObjectInRoom(roomRef, clean); ok {
				return roomRef + "@" + strings.TrimPrefix(obj.Name, "@"), true
			}
		}
	}
	return "", false
}

func (e *Engine) objectDescriptionTargetFromBase(base string) (objectDescriptionTarget, bool) {
	base = normalizeObjectBaseKey(base)
	if strings.HasPrefix(base, "#") {
		at := strings.LastIndex(base, "@")
		if at <= 0 || at == len(base)-1 {
			return objectDescriptionTarget{}, false
		}
		roomRef := base[:at]
		objName := base[at+1:]
		obj, ok := e.getLocalObjectInRoom(roomRef, objName)
		if !ok {
			return objectDescriptionTarget{}, false
		}
		roomData, ok := e.getRoom(roomRef)
		if !ok {
			return objectDescriptionTarget{}, false
		}
		section := getSection(roomData, "@", obj.Name)
		return objectDescriptionTarget{
			canonical: strings.TrimPrefix(obj.Name, "@"),
			ctxRoom:   roomRef,
			section:   section,
		}, true
	}

	clean := strings.TrimLeft(base, "@")
	obj, path, ok := e.loadGlobalObjectDef(clean)
	if !ok {
		return objectDescriptionTarget{}, false
	}
	section, _ := e.getObject(obj.Name)
	if section == "" {
		if data, err := e.ReadGameFile(path); err == nil {
			section = getSection(string(data), "@", obj.Name)
		}
	}
	return objectDescriptionTarget{
		canonical: strings.TrimPrefix(obj.Name, "@"),
		ctxRoom:   "",
		section:   section,
	}, true
}

func (e *Engine) resolveObjectDescriptionTarget(ref string) (objectDescriptionTarget, bool) {
	base, ok := e.resolveObjectBase(ref)
	if !ok {
		return objectDescriptionTarget{}, false
	}
	return e.objectDescriptionTargetFromBase(base)
}
