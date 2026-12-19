package engine

import "strings"

// implicitObjectParent is the global template every object falls back to
// after its explicit < parent chain (unless it is _object itself).
const implicitObjectParent = "_object"

// effectiveObjectParent returns the next parent to inspect for an object.
// An explicit < parent always wins. When none is set, every object except
// _object itself implicitly falls back to _object. The implicit flag is true
// only for that fallback; callers use it to keep missing explicit parents an
// error while a missing _object is silently ignored.
func effectiveObjectParent(objName, explicitParent string) (parent string, implicit bool) {
	cleanParent := strings.TrimPrefix(strings.TrimSpace(explicitParent), "@")
	if cleanParent != "" {
		return cleanParent, false
	}
	cleanObj := strings.TrimPrefix(strings.TrimSpace(objName), "@")
	if strings.EqualFold(cleanObj, implicitObjectParent) {
		return "", false
	}
	return implicitObjectParent, true
}

func isImplicitObjectParentRef(name string) bool {
	return strings.EqualFold(strings.TrimPrefix(strings.TrimSpace(name), "@"), implicitObjectParent)
}
