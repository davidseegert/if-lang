package engine

import (
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// Location handling: $_location is a parent pointer. It may name a room
// (#hall), the inventory sentinel (_inventory), the hidden sentinel
// (#_hidden), or any object state key (@chest for a global object,
// #hall@chest for a room-local one). Scope and inventory checks follow
// the parent chain transitively instead of comparing a single value, so
// an object inside a container inside a room (or in the inventory) is
// reachable exactly when its chain reaches the current room/inventory
// without crossing a closed container.

const maxLocationChainDepth = 32

func (e *Engine) loadLocationState() map[string]string {
	personal, err := e.readKeyValueFile(e.getCurrentFilePath())
	if err != nil {
		personal = map[string]string{}
	}
	store := e.sharedStore()
	if store == nil {
		return personal
	}
	merged := make(map[string]string, len(personal))
	for k, v := range personal {
		if e.isSharedStateKey(k) {
			// Ignore stale personal entries for keys now owned by the world store.
			continue
		}
		merged[k] = v
	}
	for k, v := range store.SnapshotSharedState() {
		merged[k] = v
	}
	return merged
}

// stateLookupCI looks up key in state case-insensitively (state keys are
// written with canonical casing, but scopes may be built from player
// input or aliases with different casing).
func stateLookupCI(state map[string]string, key string) (string, bool) {
	if v, ok := state[key]; ok {
		return v, true
	}
	for k, v := range state {
		if strings.EqualFold(k, key) {
			return v, true
		}
	}
	return "", false
}

// isRoomParentRef reports whether the canonical parent value is a plain
// room reference (#hall) rather than an object key (#hall@chest, @chest).
func isRoomParentRef(s string) bool {
	return strings.HasPrefix(s, "#") && !strings.Contains(s, "@")
}

// normalizeObjectBaseKey makes a base key (@obj or #room@obj) explicit
// without changing case, so state lookups use it verbatim.
func normalizeObjectBaseKey(base string) string {
	base = strings.TrimSpace(base)
	if base == "" {
		return base
	}
	if user, ok := parsePlayerHolder(base); ok {
		return playerHolderPrefix + user
	}
	if strings.HasPrefix(base, "#") {
		at := strings.LastIndex(base, "@")
		if at >= 0 {
			room := strings.TrimSuffix(extractRoomName(base[:at]), ".if")
			return "#" + room + "@" + base[at+1:]
		}
		return "#" + strings.TrimSuffix(extractRoomName(base), ".if")
	}
	return "@" + strings.TrimLeft(base, "@")
}

// definitionLocation returns the object's own declared $ _location value
// (its authored starting parent), if any. Inherited template values are
// deliberately not consulted: placement is per-instance.
func (e *Engine) definitionLocation(baseKey string) (string, bool) {
	baseKey = normalizeObjectBaseKey(baseKey)
	if strings.HasPrefix(baseKey, "#") && strings.Contains(baseKey, "@") {
		at := strings.LastIndex(baseKey, "@")
		roomRef := baseKey[:at]
		objName := baseKey[at+1:]
		if obj, ok := e.getLocalObjectInRoom(roomRef, objName); ok {
			if v, ok := obj.Variables["_location"]; ok {
				return v, true
			}
		}
		return "", false
	}
	clean := strings.TrimLeft(baseKey, "@")
	if obj, _, ok := e.loadGlobalObjectDef(clean); ok {
		if v, ok := obj.Variables["_location"]; ok {
			return v, true
		}
	}
	return "", false
}

// canonicalParentValue converts a raw $_location value (state value or
// authored $ _location default) into canonical stored form: a room ref,
// _inventory, #_hidden, or a fully-qualified object state key. contextBase
// is the child's own state key, used to prefer same-room parents written
// as plain @name.
func (e *Engine) canonicalParentValue(raw, contextBase string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if unq, err := strconv.Unquote(raw); err == nil {
		raw = unq
	}
	if user, ok := parsePlayerHolder(raw); ok {
		return playerHolderPrefix + user
	}
	if strings.EqualFold(raw, "#_hidden") {
		return "#_hidden"
	}
	if strings.HasPrefix(raw, "#") {
		if strings.Contains(raw, "@") {
			return normalizeObjectBaseKey(raw)
		}
		return "#" + strings.TrimSuffix(extractRoomName(raw), ".if")
	}
	clean := strings.TrimLeft(raw, "@")
	if strings.EqualFold(clean, "_player") {
		return defaultPlayerBase
	}
	if strings.HasPrefix(contextBase, "#") && strings.Contains(contextBase, "@") {
		at := strings.LastIndex(contextBase, "@")
		roomRef := contextBase[:at]
		if obj, ok := e.getLocalObjectInRoom(roomRef, clean); ok {
			return roomRef + "@" + strings.TrimPrefix(obj.Name, "@")
		}
	}
	return e.getObjectStateKey("@" + clean)
}

// baseSuffixLookup finds a state value whose key ends with the given
// object base + suffix, tolerating a missing @ prefix (older/hand-written
// state keys) and casing differences.
func baseSuffixLookup(state map[string]string, baseKey string, suffix string) (string, bool) {
	baseKey = normalizeObjectBaseKey(baseKey)
	candidates := []string{strings.ToLower(baseKey + suffix), strings.ToLower(strings.TrimPrefix(baseKey, "@") + suffix)}
	for k, v := range state {
		lk := strings.ToLower(k)
		for _, c := range candidates {
			if strings.HasSuffix(lk, c) {
				return v, true
			}
		}
	}
	return "", false
}

// effectiveParent returns the canonical parent of the object with the
// given state base key: the $_location state value if present, else the
// authored $ _location default, else the implicit home (its defining
// room for local objects, implicit for global ones).
func (e *Engine) effectiveParent(baseKey string, state map[string]string) string {
	return e.effectiveParentImplicit(baseKey, state, "#_hidden")
}

func (e *Engine) effectiveParentImplicit(baseKey string, state map[string]string, implicit string) string {
	baseKey = normalizeObjectBaseKey(baseKey)
	if v, ok := baseSuffixLookup(state, baseKey, "$_location"); ok {
		return e.canonicalParentValue(v, baseKey)
	}
	if v, ok := e.definitionLocation(baseKey); ok {
		return e.canonicalParentValue(v, baseKey)
	}
	if strings.EqualFold(baseKey, defaultPlayerBase) {
		return e.resolveStartRoom()
	}
	if strings.HasPrefix(baseKey, "#") && strings.Contains(baseKey, "@") {
		return baseKey[:strings.LastIndex(baseKey, "@")]
	}
	return e.canonicalParentValue(implicit, baseKey)
}

// isClosedContainer reports whether the object at baseKey declares its
// contents sealed ($open false / $_open false, state winning over the
// authored default via normal variable resolution).
func (e *Engine) isClosedContainer(baseKey string) bool {
	baseKey = normalizeObjectBaseKey(baseKey)
	for _, name := range []string{"open", "_open"} {
		v, ok := e.getVariable(baseKey + "$" + name)
		if ok {
			return strings.EqualFold(strings.TrimSpace(v), "false")
		}
	}
	return false
}

// chainReaches walks baseKey's parent chain looking for any target in
// targets (canonical values, compared case-insensitively). When
// respectClosed is set, crossing a closed container stops the walk.
// implicitFirst is the parent assumed for a global object with no stored
// or declared location (used for objects listed in the current room).
func (e *Engine) chainReaches(baseKey string, state map[string]string, implicitFirst string, targets map[string]bool, respectClosed bool) bool {
	visited := map[string]bool{}
	cur := normalizeObjectBaseKey(baseKey)
	implicit := implicitFirst
	for depth := 0; depth < maxLocationChainDepth; depth++ {
		parent := e.effectiveParentImplicit(cur, state, implicit)
		implicit = "#_hidden"
		if targets[strings.ToLower(parent)] {
			return true
		}
		if parent == "" || strings.EqualFold(parent, "#_hidden") || isAnyInventoryParent(parent) || isRoomParentRef(parent) {
			return false
		}
		key := strings.ToLower(parent)
		if visited[key] {
			return false
		}
		visited[key] = true
		if respectClosed && (e.isClosedContainer(parent) || e.isOtherMudPlayerParent(parent)) {
			return false
		}
		cur = parent
	}
	return false
}

func (e *Engine) currentRoomParentValue() string {
	if rn := e.CurrentRoomName(); rn != "" {
		return "#" + strings.TrimSuffix(extractRoomName(rn), ".if")
	}
	return ""
}

// objectInScope reports whether the object is visible/reachable from the
// current room: its chain reaches the current room or the inventory
// without crossing a closed container.
func (e *Engine) objectInScope(baseKey string, state map[string]string, implicitFirst string) bool {
	return e.objectInScopeRoom(baseKey, state, implicitFirst, "")
}

// objectInScopeRoom is objectInScope with an explicit target room (the
// room whose object list is being scanned, which in synthetic calls may
// differ from the engine's current room).
func (e *Engine) objectInScopeRoom(baseKey string, state map[string]string, implicitFirst string, targetRoom string) bool {
	targets := e.currentPlayerInventoryTargets()
	if cr := e.currentRoomParentValue(); cr != "" {
		targets[strings.ToLower(cr)] = true
	}
	if targetRoom != "" {
		targets[strings.ToLower(targetRoom)] = true
	}
	return e.chainReaches(baseKey, state, implicitFirst, targets, true)
}

// objectInInventoryChain reports whether the object's chain reaches
// the current player's inventory at all (possession, ignoring closed containers).
func (e *Engine) objectInInventoryChain(baseKey string, state map[string]string) bool {
	return e.chainReaches(baseKey, state, "#_hidden", e.currentPlayerInventoryTargets(), false)
}

// objectInInventoryScope is like objectInInventoryChain but respects
// closed containers: contents of a closed container in the inventory
// are carried, but not usable.
func (e *Engine) objectInInventoryScope(baseKey string, state map[string]string) bool {
	return e.chainReaches(baseKey, state, "#_hidden", e.currentPlayerInventoryTargets(), true)
}

// objectIsInside reports whether ancestorCanonical (canonical parent
// form) appears anywhere in the child's structural parent chain.
func (e *Engine) objectIsInside(childBase string, ancestorCanonical string, state map[string]string) bool {
	visited := map[string]bool{}
	cur := normalizeObjectBaseKey(childBase)
	for depth := 0; depth < maxLocationChainDepth; depth++ {
		parent := e.effectiveParent(cur, state)
		if strings.EqualFold(parent, ancestorCanonical) {
			return true
		}
		if parent == "" || strings.EqualFold(parent, "#_hidden") || isAnyInventoryParent(parent) || isRoomParentRef(parent) {
			return false
		}
		key := strings.ToLower(parent)
		if visited[key] {
			return false
		}
		visited[key] = true
		cur = parent
	}
	return false
}

// wouldCreateLocationCycle reports whether setting child's parent to
// parentCanonical would make the child its own ancestor.
func (e *Engine) wouldCreateLocationCycle(childBase string, parentCanonical string, state map[string]string) bool {
	childBase = normalizeObjectBaseKey(childBase)
	if strings.EqualFold(childBase, parentCanonical) {
		return true
	}
	return e.objectIsInside(parentCanonical, childBase, state)
}

// objectDisplayName renders a state base key's object name for display:
// the segment after the last '@', with '_' word separators shown as
// spaces (canonical names use underscores, e.g. @silver_key displays
// as "silver key").
func objectDisplayName(baseKey string) string {
	if at := strings.LastIndex(baseKey, "@"); at >= 0 {
		baseKey = baseKey[at+1:]
	}
	return strings.ReplaceAll(baseKey, "_", " ")
}

// allDefinedObjectBases enumerates the state base key of every defined
// object (room-local and global), so children that exist only as
// authored $ _location defaults — with no state key yet — are found too.
func (e *Engine) allDefinedObjectBases() []string {
	seen := map[string]bool{}
	var bases []string
	add := func(base string) {
		base = normalizeObjectBaseKey(base)
		key := strings.ToLower(base)
		if base == "" || seen[key] {
			return
		}
		seen[key] = true
		bases = append(bases, base)
	}
	for _, rn := range e.getAllRoomNames() {
		room, ok := e.loadRoomAbstraction("#"+rn, false)
		if !ok {
			continue
		}
		for _, o := range room.Objects {
			name := strings.TrimPrefix(o.Name, "@")
			if e.GameFileExists(filepath.Join(e.getGameFolderPath(), "objects", name+".if")) {
				add("@" + name)
			} else {
				add("#" + rn + "@" + name)
			}
		}
	}
	e.FindDefinition("objects", "", func(content string, path string) bool {
		abs, ok := e.loadFileAbstraction(content, "", false)
		if !ok {
			return false
		}
		for _, o := range abs.Objects {
			add("@" + strings.TrimPrefix(o.Name, "@"))
		}
		return false
	})
	return bases
}

// globalObjectBases enumerates the state base keys of objects defined in the
// global objects/ directory or data/objects.if.
func (e *Engine) globalObjectBases() []string {
	seen := map[string]bool{}
	var bases []string
	add := func(name string) {
		clean := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(name), "@"))
		if clean == "" {
			return
		}
		base := "@" + clean
		key := strings.ToLower(base)
		if seen[key] {
			return
		}
		seen[key] = true
		bases = append(bases, base)
	}
	e.FindDefinition("objects", "", func(content string, path string) bool {
		abs, ok := e.loadFileAbstraction(content, "", false)
		if !ok {
			return false
		}
		for _, o := range abs.Objects {
			add(o.Name)
		}
		return false
	})
	return bases
}

// authoredParent returns the object's authored initial parent: an explicit
// $ _location default, otherwise its defining room for room-local objects,
// otherwise #_hidden for global objects.
func (e *Engine) authoredParent(baseKey string) string {
	baseKey = normalizeObjectBaseKey(baseKey)
	if v, ok := e.definitionLocation(baseKey); ok {
		return e.canonicalParentValue(v, baseKey)
	}
	if strings.EqualFold(baseKey, defaultPlayerBase) {
		return e.resolveStartRoom()
	}
	if strings.HasPrefix(baseKey, "#") && strings.Contains(baseKey, "@") {
		return baseKey[:strings.LastIndex(baseKey, "@")]
	}
	return e.canonicalParentValue("#_hidden", baseKey)
}

// objectMovedBase reports whether the object's current direct parent differs
// from its authored initial location. Nested contents keep their own parent
// pointer, so moving a container does not mark its contents as moved.
func (e *Engine) objectMovedBase(baseKey string, state map[string]string) bool {
	baseKey = normalizeObjectBaseKey(baseKey)
	return !strings.EqualFold(e.effectiveParent(baseKey, state), e.authoredParent(baseKey))
}

// objectChildBases returns the sorted state base keys of every object
// whose direct parent is parentCanonical: state-placed children plus
// children that only exist as authored $ _location defaults.
func (e *Engine) objectChildBases(parentCanonical string, state map[string]string) []string {
	seen := map[string]bool{}
	var children []string
	consider := func(base string) {
		base = normalizeObjectBaseKey(base)
		key := strings.ToLower(base)
		if base == "" || seen[key] {
			return
		}
		seen[key] = true
		if strings.EqualFold(e.effectiveParent(base, state), parentCanonical) {
			children = append(children, base)
		}
	}
	for key := range state {
		if strings.HasSuffix(strings.ToLower(key), "$_location") {
			consider(key[:len(key)-len("$_location")])
		}
	}
	for _, base := range e.allDefinedObjectBases() {
		consider(base)
	}
	slices.SortFunc(children, func(a, b string) int {
		da, db := strings.ToLower(e.displayNameForObjectBaseKey(a)), strings.ToLower(e.displayNameForObjectBaseKey(b))
		if da != db {
			if da < db {
				return -1
			}
			return 1
		}
		if strings.ToLower(a) < strings.ToLower(b) {
			return -1
		}
		if strings.ToLower(a) > strings.ToLower(b) {
			return 1
		}
		return 0
	})
	return children
}

// mergeSortedObjectBases combines two slices of object base keys without
// duplicates and sorts them by display name (then canonical key).
func mergeSortedObjectBases(e *Engine, a, b []string) []string {
	if len(b) == 0 {
		return a
	}
	seen := make(map[string]bool, len(a)+len(b))
	out := make([]string, 0, len(a)+len(b))
	for _, list := range [][]string{a, b} {
		for _, base := range list {
			k := strings.ToLower(base)
			if seen[k] {
				continue
			}
			seen[k] = true
			out = append(out, base)
		}
	}
	slices.SortFunc(out, func(x, y string) int {
		dx, dy := strings.ToLower(e.displayNameForObjectBaseKey(x)), strings.ToLower(e.displayNameForObjectBaseKey(y))
		if dx != dy {
			if dx < dy {
				return -1
			}
			return 1
		}
		if strings.ToLower(x) < strings.ToLower(y) {
			return -1
		}
		if strings.ToLower(x) > strings.ToLower(y) {
			return 1
		}
		return 0
	})
	return out
}
