package engine

import (
	"path/filepath"
	"strings"
)

const inventoryHolderPrefix = "_inventory:"

// reservedSharedSystemVars lists system variables that are session/player-only,
// read-only metadata, or governed by @* object ownership and therefore cannot
// be declared with $*.
var reservedSharedSystemVars = map[string]bool{
	"_room":                     true,
	"_focus":                    true,
	"_input":                    true,
	"_object":                   true,
	"_player":                   true,
	"_player_name":              true,
	"_mud":                      true,
	"_go":                       true,
	"_js":                       true,
	"_c":                        true,
	"_z":                        true,
	"_glulx":                    true,
	"_php":                      true,
	"_ai_mode":                  true,
	"_name":                     true,
	"_room_name":                true,
	"_object_name":              true,
	"_location":                 true,
	"_amount":                   true,
	"_id":                       true,
	"_language":                 true,
	"_start_room":               true,
	"_prompt":                   true,
	"_tags":                     true,
	"_debug":                    true,
	"_describe_room_objects":    true,
	"_describe_dropped_objects": true,
	"_shared_drop_on_logout":    true,
}

// IsReservedSharedVarName reports whether name is a system variable that
// cannot be declared with $*.
func IsReservedSharedVarName(name string) bool {
	low := strings.ToLower(strings.TrimPrefix(name, "$"))
	if reservedSharedSystemVars[low] {
		return true
	}
	return strings.HasPrefix(low, "_message_")
}

// sharedIndex caches the static set of $* variables and @* objects declared in
// read-only game files so every read/write/unset routes in O(1) to either
// WorldStore or player stateCache without ever reading twice.
type sharedIndex struct {
	globalVars map[string]bool            // lowercase varName -> true
	roomVars   map[string]map[string]bool // lowercase roomName -> lowercase varName -> true
	objects    map[string]bool            // lowercase canonical base key ("@obj" or "#room@obj") -> true
	objectVars map[string]map[string]bool // lowercase canonical base key -> lowercase varName -> true
}

func (e *Engine) GetWorldDirPath() string {
	return filepath.Join(e.getGameSaveFolderPath(), "_world")
}

func (e *Engine) sharedStore() SharedStateStore {
	if !e.MudMode || e.Mud == nil {
		return nil
	}
	if store, ok := e.Mud.(SharedStateStore); ok {
		return store
	}
	return nil
}

func (e *Engine) ensureSharedIndex() *sharedIndex {
	e.mu.RLock()
	idx := e.sharedIndexCache
	e.mu.RUnlock()
	if idx != nil {
		return idx
	}

	built := &sharedIndex{
		globalVars: make(map[string]bool),
		roomVars:   make(map[string]map[string]bool),
		objects:    make(map[string]bool),
		objectVars: make(map[string]map[string]bool),
	}

	// 1. Global variables.if ($* declarations)
	if data, err := e.ReadGameFile(e.getVariablesFilePath()); err == nil {
		for _, line := range strings.Split(string(data), "\n") {
			trimmed := strings.TrimSpace(line)
			if trimmed == "" || strings.HasPrefix(trimmed, "'") {
				continue
			}
			tokens := splitQuotedString(line)
			if len(tokens) >= 3 && tokens[0].Value == "$*" {
				name := strings.TrimPrefix(tokens[1].Value, "$")
				if !IsReservedSharedVarName(name) {
					built.globalVars[strings.ToLower(name)] = true
				}
			}
		}
	}

	// 2. Rooms ($* room vars, @* room-local objects, and $* on personal room objects)
	for _, rn := range e.getAllRoomNames() {
		rAbs, ok := e.loadRoomAbstraction("#"+rn, false)
		if !ok {
			continue
		}
		roomLow := strings.ToLower(rn)
		for varName := range rAbs.SharedVariables {
			if IsReservedSharedVarName(varName) {
				continue
			}
			if built.roomVars[roomLow] == nil {
				built.roomVars[roomLow] = make(map[string]bool)
			}
			built.roomVars[roomLow][strings.ToLower(varName)] = true
		}
		for _, obj := range rAbs.Objects {
			canonObj := strings.TrimPrefix(obj.Name, "@")
			if canonObj == "" {
				continue
			}
			baseLow := strings.ToLower("#" + rn + "@" + canonObj)
			if obj.Shared {
				built.objects[baseLow] = true
			}
			for varName := range obj.SharedVariables {
				if IsReservedSharedVarName(varName) {
					continue
				}
				if built.objectVars[baseLow] == nil {
					built.objectVars[baseLow] = make(map[string]bool)
				}
				built.objectVars[baseLow][strings.ToLower(varName)] = true
			}
		}
	}

	// 3. Global objects (objects.if and objects/*.if)
	e.FindDefinition("objects", "", func(content string, path string) bool {
		abs, ok := e.loadFileAbstraction(content, "", false)
		if !ok {
			return false
		}
		for _, obj := range abs.Objects {
			canonObj := strings.TrimPrefix(obj.Name, "@")
			if canonObj == "" {
				continue
			}
			baseLow := strings.ToLower("@" + canonObj)
			if obj.Shared {
				built.objects[baseLow] = true
			}
			for varName := range obj.SharedVariables {
				if IsReservedSharedVarName(varName) {
					continue
				}
				if built.objectVars[baseLow] == nil {
					built.objectVars[baseLow] = make(map[string]bool)
				}
				built.objectVars[baseLow][strings.ToLower(varName)] = true
			}
		}
		return false
	})

	e.mu.Lock()
	if e.sharedIndexCache == nil {
		e.sharedIndexCache = built
	}
	res := e.sharedIndexCache
	e.mu.Unlock()
	return res
}

// isSharedObjectBase reports whether baseKey ("@obj" or "#room@obj") denotes a
// shared @* object.
func (e *Engine) isSharedObjectBase(baseKey string) bool {
	base := normalizeObjectBaseKey(baseKey)
	if base == "" {
		return false
	}
	idx := e.ensureSharedIndex()
	return idx.objects[strings.ToLower(base)]
}

// isSharedStateKey reports whether a canonical state key ($$var, #room$var,
// @obj$var, #room@obj$var, @obj$_location, etc.) belongs in the shared world
// store rather than a player's personal save file.
func (e *Engine) isSharedStateKey(key string) bool {
	if key == "" {
		return false
	}
	idx := e.ensureSharedIndex()

	// Explicit global: $$var or legacy $var
	if strings.HasPrefix(key, "$$") {
		varName := strings.ToLower(key[2:])
		if IsReservedSharedVarName(varName) {
			return false
		}
		return idx.globalVars[varName]
	}
	if strings.HasPrefix(key, "$") {
		varName := strings.ToLower(key[1:])
		if IsReservedSharedVarName(varName) {
			return false
		}
		return idx.globalVars[varName]
	}

	dollar := strings.LastIndex(key, "$")
	if dollar <= 0 || dollar == len(key)-1 {
		return false
	}
	prefix := key[:dollar]
	varName := strings.ToLower(key[dollar+1:])

	// Room-local object: #room@obj$var
	if strings.HasPrefix(prefix, "#") && strings.Contains(prefix, "@") {
		baseLow := strings.ToLower(normalizeObjectBaseKey(prefix))
		if idx.objects[baseLow] {
			return true
		}
		if IsReservedSharedVarName(varName) {
			return false
		}
		if vars := idx.objectVars[baseLow]; vars != nil && vars[varName] {
			return true
		}
		return false
	}

	// Room variable: #room$var
	if strings.HasPrefix(prefix, "#") {
		if IsReservedSharedVarName(varName) {
			return false
		}
		roomLow := strings.ToLower(strings.TrimSuffix(extractRoomName(prefix), ".if"))
		if vars := idx.roomVars[roomLow]; vars != nil && vars[varName] {
			return true
		}
		return false
	}

	// Global object: @obj$var or @@obj$var
	if strings.HasPrefix(prefix, "@") {
		baseLow := strings.ToLower("@" + strings.TrimLeft(prefix, "@"))
		if idx.objects[baseLow] {
			return true
		}
		if IsReservedSharedVarName(varName) {
			return false
		}
		if vars := idx.objectVars[baseLow]; vars != nil && vars[varName] {
			return true
		}
		return false
	}

	return false
}

// readStateKey reads a canonical state key from the single authoritative store
// (WorldStore if shared in MUD mode, otherwise the active player's state file).
func (e *Engine) readStateKey(key string) (string, bool) {
	if store := e.sharedStore(); store != nil && e.isSharedStateKey(key) {
		return store.ReadSharedKeyValue(key)
	}
	return e.readKeyValue(e.getCurrentFilePath(), key)
}

// writeStateKey writes a canonical state key to the single authoritative store.
// Returns false if blocked (e.g. unauthenticated MUD session attempting to
// mutate shared world state).
func (e *Engine) writeStateKey(key, value string) bool {
	if store := e.sharedStore(); store != nil && e.isSharedStateKey(key) {
		if e.CurrentUser() == "" {
			e.i18nError(ErrorNotLoggedIn)
			return false
		}
		store.WriteSharedKeyValue(key, value)
		return true
	}
	e.writeKeyValue(e.getCurrentFilePath(), key, value)
	return true
}

// deleteStateKey deletes a canonical state key from its authoritative store.
func (e *Engine) deleteStateKey(key string) bool {
	if store := e.sharedStore(); store != nil && e.isSharedStateKey(key) {
		if e.CurrentUser() == "" {
			e.i18nError(ErrorNotLoggedIn)
			return false
		}
		store.DeleteSharedKeyValue(key)
		return true
	}
	e.deleteKeyValue(e.getCurrentFilePath(), key)
	return true
}

// playerInventorySentinel returns the canonical inventory parent string for an
// object held by the current player. Personal objects (and single-player mode)
// use "_inventory"; shared @* objects in MUD mode use "_inventory:<user>".
func (e *Engine) playerInventorySentinel(isShared bool) string {
	if isShared && e.MudMode && e.sharedStore() != nil {
		if u := e.CurrentUser(); u != "" {
			return inventoryHolderPrefix + u
		}
	}
	return "_inventory"
}

// parseInventoryHolder extracts the canonical lowercase username from a
// qualified "_inventory:<user>" parent pointer.
func parseInventoryHolder(parent string) (string, bool) {
	if len(parent) <= len(inventoryHolderPrefix) {
		return "", false
	}
	if !strings.EqualFold(parent[:len(inventoryHolderPrefix)], inventoryHolderPrefix) {
		return "", false
	}
	return strings.ToLower(parent[len(inventoryHolderPrefix):]), true
}

// isAnyInventoryParent reports whether parent is "_inventory" or "_inventory:<user>".
func isAnyInventoryParent(parent string) bool {
	if strings.EqualFold(parent, "_inventory") {
		return true
	}
	_, ok := parseInventoryHolder(parent)
	return ok
}

// currentPlayerInventoryTargets returns the set of lowercase inventory parent
// strings belonging to the current player.
func (e *Engine) currentPlayerInventoryTargets() map[string]bool {
	targets := map[string]bool{"_inventory": true}
	if e.MudMode && e.sharedStore() != nil {
		if u := e.CurrentUser(); u != "" {
			targets[inventoryHolderPrefix+strings.ToLower(u)] = true
		}
	}
	return targets
}

// objectHolderUser returns the canonical lowercase username holding baseKey
// (directly or transitively via a held @* container), or "" if not held by a
// named MUD player.
func (e *Engine) objectHolderUser(baseKey string, state map[string]string) string {
	if !e.MudMode || e.sharedStore() == nil || !e.isSharedObjectBase(baseKey) {
		return ""
	}
	visited := map[string]bool{}
	cur := normalizeObjectBaseKey(baseKey)
	for depth := 0; depth < maxLocationChainDepth; depth++ {
		parent := e.effectiveParent(cur, state)
		if user, ok := parseInventoryHolder(parent); ok {
			return user
		}
		if parent == "" || strings.EqualFold(parent, "#_hidden") || strings.EqualFold(parent, "_inventory") || isRoomParentRef(parent) {
			return ""
		}
		key := strings.ToLower(parent)
		if visited[key] {
			return ""
		}
		visited[key] = true
		cur = parent
	}
	return ""
}

// isCurrentPlayerInventoryParent reports whether parent directly names the
// active player's inventory ("_inventory" or "_inventory:<currentUser>").
func (e *Engine) isCurrentPlayerInventoryParent(parent string) bool {
	if strings.EqualFold(parent, "_inventory") {
		return true
	}
	if user, ok := parseInventoryHolder(parent); ok && e.MudMode && e.sharedStore() != nil {
		return e.CurrentUser() != "" && strings.EqualFold(user, e.CurrentUser())
	}
	return false
}

// ReleaseSharedOnDisconnect releases held shared @* items when a session ends
// if _shared_drop_on_logout is enabled.
func (e *Engine) ReleaseSharedOnDisconnect() {
	e.onPlayerReleaseShared(e.CurrentUser())
}

// onPlayerReleaseShared drops/unsets shared @* items held by username if
// _shared_drop_on_logout is enabled in game config.
func (e *Engine) onPlayerReleaseShared(username string) {
	if username == "" {
		return
	}
	store := e.sharedStore()
	if store == nil {
		return
	}
	if !e.GetConfigBool("_shared_drop_on_logout", false) {
		return
	}
	store.UnsetSharedByValue(inventoryHolderPrefix + strings.ToLower(username))
	_ = store.FlushSharedState()
}
