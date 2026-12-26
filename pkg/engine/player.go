package engine

import (
	"path/filepath"
	"strings"
)

const (
	defaultPlayerBase  = "@_player"
	playerHolderPrefix = "@_player:"
)

// resolveStartRoom returns the starting room ref (e.g. "#_main", "#_login", "#hall")
// derived from @_player's authored `$ _location`, defaulting to "#_login" in MUD mode
// when rooms/_login.if exists, otherwise "#_main".
func (e *Engine) resolveStartRoom() string {
	if raw, ok := e.definitionLocation(defaultPlayerBase); ok {
		raw = strings.TrimSpace(cleanConfigValue(raw))
		if strings.HasPrefix(raw, "#") && !strings.Contains(raw, "@") && !strings.EqualFold(raw, "#_hidden") {
			name := strings.TrimSuffix(extractRoomName(raw), ".if")
			if name != "" {
				return "#" + name
			}
		}
	}
	if e.MudMode {
		loginPath := filepath.Join(e.getRoomsPath(), "_login.if")
		if e.GameFileExists(loginPath) {
			return "#_login"
		}
	}
	return "#_main"
}

// activePlayerBase returns the canonical state base key of the currently
// controlled player object (e.g. "@_player", "@bob", or "#alley@bob").
func (e *Engine) activePlayerBase() string {
	if v, ok := e.readKeyValue(e.getCurrentFilePath(), "$_player"); ok && strings.TrimSpace(v) != "" {
		return normalizeObjectBaseKey(v)
	}
	return defaultPlayerBase
}

// activePlayerAuthorRef returns the author-facing object reference for the
// active player (e.g. "@_player" or "@bob").
func (e *Engine) activePlayerAuthorRef() string {
	base := e.activePlayerBase()
	if strings.HasPrefix(base, "#") && strings.Contains(base, "@") {
		return "@" + base[strings.LastIndex(base, "@")+1:]
	}
	if user, ok := parsePlayerHolder(base); ok && user != "" {
		return defaultPlayerBase
	}
	return base
}

// activePlayerInventoryKey returns the canonical parent key written into an
// item's $_location when held by the active player.
// In MUD mode for shared @* items held by the default @_player, uses "@_player:<user>".
func (e *Engine) activePlayerInventoryKey(isShared bool) string {
	base := e.activePlayerBase()
	if strings.EqualFold(base, defaultPlayerBase) && isShared && e.MudMode && e.sharedStore() != nil {
		if u := e.CurrentUser(); u != "" {
			return playerHolderPrefix + u
		}
	}
	return base
}

// isActivePlayer reports whether baseKey denotes the currently controlled player object.
func (e *Engine) isActivePlayer(baseKey string) bool {
	norm := normalizeObjectBaseKey(baseKey)
	if norm == "" {
		return false
	}
	active := e.activePlayerBase()
	if strings.EqualFold(norm, active) {
		return true
	}
	if strings.EqualFold(active, defaultPlayerBase) && e.MudMode && e.CurrentUser() != "" {
		if strings.EqualFold(norm, playerHolderPrefix+e.CurrentUser()) {
			return true
		}
	}
	return false
}

// isAnyPlayerHolderParent reports whether parent is "@_player:<user>".
func isAnyPlayerHolderParent(parent string) bool {
	_, ok := parsePlayerHolder(parent)
	return ok
}

// parsePlayerHolder extracts the canonical lowercase username from "@_player:<user>".
func parsePlayerHolder(parent string) (string, bool) {
	if len(parent) <= len(playerHolderPrefix) {
		return "", false
	}
	if !strings.EqualFold(parent[:len(playerHolderPrefix)], playerHolderPrefix) {
		return "", false
	}
	return strings.ToLower(parent[len(playerHolderPrefix):]), true
}

// isOtherMudPlayerParent reports whether parent belongs to another live MUD
// player (either "@_player:<other>" or a shared @* object currently controlled
// by another session). Used by chainReaches so items inside other live players
// are never pulled into room scope.
func (e *Engine) isOtherMudPlayerParent(parent string) bool {
	if user, ok := parsePlayerHolder(parent); ok {
		if e.MudMode && e.CurrentUser() != "" && strings.EqualFold(user, e.CurrentUser()) {
			return false
		}
		return true
	}
	if e.MudMode && e.sharedStore() != nil && e.isSharedObjectBase(parent) {
		if ctrl := e.sharedActorController(parent); ctrl != "" && !strings.EqualFold(ctrl, e.CurrentUser()) {
			return true
		}
	}
	return false
}

// sharedActorController returns the lowercase username currently controlling a
// shared @* actor object, or "" if uncontrolled.
func (e *Engine) sharedActorController(baseKey string) string {
	store := e.sharedStore()
	if store == nil {
		return ""
	}
	v, ok := store.ReadSharedKeyValue(normalizeObjectBaseKey(baseKey) + "$_controller")
	if !ok {
		return ""
	}
	return strings.ToLower(strings.TrimSpace(v))
}

// releaseSharedActorControl releases any shared @* actor currently controlled
// by username.
func (e *Engine) releaseSharedActorControl(username string) {
	if username == "" {
		return
	}
	store := e.sharedStore()
	if store == nil {
		return
	}
	want := strings.ToLower(username)
	snap := store.SnapshotSharedState()
	changed := false
	for k, v := range snap {
		if strings.HasSuffix(strings.ToLower(k), "$_controller") && strings.EqualFold(strings.TrimSpace(v), want) {
			store.DeleteSharedKeyValue(k)
			changed = true
		}
	}
	if changed {
		_ = store.FlushSharedState()
	}
}

// enclosingRoomForObject walks up the parent chain of baseKey to find the
// enclosing room ref ("#room"), or "" if hidden / not in any room.
func (e *Engine) enclosingRoomForObject(baseKey string, state map[string]string) string {
	cur := normalizeObjectBaseKey(baseKey)
	visited := map[string]bool{}
	for depth := 0; depth < maxLocationChainDepth; depth++ {
		if isRoomParentRef(cur) {
			if strings.EqualFold(cur, "#_hidden") {
				return ""
			}
			return cur
		}
		parent := e.effectiveParent(cur, state)
		if parent == "" || strings.EqualFold(parent, "#_hidden") {
			return ""
		}
		if isRoomParentRef(parent) {
			return parent
		}
		if isAnyPlayerHolderParent(parent) {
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

// activePlayerDisplayName resolves $_player_name: authored $_name on the active
// player object, falling back to MUD display name for default @_player, else
// humanized name for non-default actors (or "" for uncustomized @_player).
func (e *Engine) activePlayerDisplayName() string {
	base := e.activePlayerBase()
	if name, ok := e.authoredObjectName(base); ok && name != "" {
		return name
	}
	if strings.EqualFold(base, defaultPlayerBase) {
		if e.MudMode && e.CurrentUser() != "" {
			return e.CurrentDisplayName()
		}
		return ""
	}
	return e.displayNameForObjectBaseKey(base)
}

// authoredObjectName checks for an explicit $_name variable on baseKey (state or authored).
func (e *Engine) authoredObjectName(baseKey string) (string, bool) {
	baseKey = normalizeObjectBaseKey(baseKey)
	if v, ok := e.readStateKey(baseKey + "$_name"); ok && strings.TrimSpace(v) != "" {
		return cleanConfigValue(v), true
	}
	if strings.HasPrefix(baseKey, "#") && strings.Contains(baseKey, "@") {
		at := strings.LastIndex(baseKey, "@")
		if obj, ok := e.getLocalObjectInRoom(baseKey[:at], baseKey[at+1:]); ok {
			if v, ok := obj.Variables["_name"]; ok && strings.TrimSpace(v) != "" {
				return cleanConfigValue(v), true
			}
		}
		return "", false
	}
	clean := strings.TrimLeft(baseKey, "@")
	if obj, _, ok := e.loadGlobalObjectDef(clean); ok {
		if v, ok := obj.Variables["_name"]; ok && strings.TrimSpace(v) != "" {
			return cleanConfigValue(v), true
		}
	}
	return "", false
}

// setActivePlayer implements the `player_set <@obj>` word.
func (e *Engine) setActivePlayer(targetRef string) {
	if targetRef == "" {
		return
	}
	if !e.objectDefinedAnywhere(targetRef) {
		e.i18nError(ErrorObjectDoesNotExist, targetRef)
		return
	}
	targetBase := e.getObjectStateKey(targetRef)
	state := e.loadLocationState()
	targetRoom := e.enclosingRoomForObject(targetBase, state)
	if targetRoom == "" || strings.EqualFold(targetRoom, "#_hidden") {
		e.printfOut("ERROR: Cannot switch player to hidden object [%s].\n", targetRef)
		return
	}

	// Verify target room file exists
	roomPath := e.roomNameToRoomPath(targetRoom)
	if _, err := e.readRoomFile(roomPath, isMainRoomRef(targetRoom)); err != nil {
		e.i18nError(ErrorRoomDoesNotExist, targetRoom)
		return
	}

	// MUD exclusive possession lock for shared @* actors
	if e.MudMode && e.sharedStore() != nil {
		if e.CurrentUser() == "" && e.isSharedObjectBase(targetBase) {
			e.i18nError(ErrorNotLoggedIn)
			return
		}
		if e.isSharedObjectBase(targetBase) {
			if ctrl := e.sharedActorController(targetBase); ctrl != "" && !strings.EqualFold(ctrl, e.CurrentUser()) {
				e.printfOut("ERROR: Object [%s] is already controlled by another player.\n", targetRef)
				return
			}
		}
		prevBase := e.activePlayerBase()
		if !strings.EqualFold(prevBase, targetBase) && e.isSharedObjectBase(prevBase) {
			if ctrl := e.sharedActorController(prevBase); strings.EqualFold(ctrl, e.CurrentUser()) {
				e.sharedStore().DeleteSharedKeyValue(prevBase + "$_controller")
			}
		}
		if e.isSharedObjectBase(targetBase) {
			e.sharedStore().WriteSharedKeyValue(targetBase+"$_controller", e.CurrentUser())
			_ = e.sharedStore().FlushSharedState()
		}
	}

	e.writeKeyValue(e.getCurrentFilePath(), "$_player", targetBase)

	oldRoom := e.CurrentRoomName()
	if !sameRoomRef(oldRoom, targetRoom) {
		e.transitionToRoom(targetRoom)
	}
}

// transitionToRoom performs the standard room switch lifecycle (_exit, MUD
// leave/enter broadcasts, $_focus clear, $_room update, _enter, look, room players).
func (e *Engine) transitionToRoom(roomRef string) {
	e.flushActiveLookFrames()

	oldRoom := e.CurrentRoomName()
	if oldRoom != "" {
		e.executeRoomLifecycle(oldRoom, "_exit")
	}

	if e.MudMode && e.Mud != nil && e.CurrentUser() != "" {
		msg := e.getTranslation(MudUserLeftRoom, e.CurrentDisplayName())
		e.Mud.Broadcast(oldRoom, msg)
	}

	e.deleteKeyValue(e.getCurrentFilePath(), "$_focus")
	e.writeKeyValue(e.getCurrentFilePath(), "$_room", roomRef)
	e.SetScriptContext(roomRef, "")

	e.executeRoomLifecycle(roomRef, "_enter")
	e.renderCurrentRoomWithLook()

	if e.MudMode && e.Mud != nil && e.CurrentUser() != "" {
		msg := e.getTranslation(MudUserEnteredRoom, e.CurrentDisplayName())
		e.Mud.Broadcast(e.CurrentRoomName(), msg)
	}

	e.printUsersInRoom()
}
