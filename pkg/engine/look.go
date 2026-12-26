package engine

import "strings"

// roomLookFrame tracks one active room-body render. A room body can trigger
// goto/look (for example a transition room that ends with ": goto #hallway");
// when that happens the old frame's look pipeline is finalized before the
// transition and marked done so the outer render does not run it again.
type roomLookFrame struct {
	room      string
	afterDone bool
}

// flushActiveLookFrames finalizes the innermost still-open look frame. It is
// called before a room transition so the old room gets its auto-descriptions
// and _after_look callback while it is still the current room.
func (e *Engine) flushActiveLookFrames() {
	for i := len(e.roomLookFrames) - 1; i >= 0; i-- {
		frame := e.roomLookFrames[i]
		if frame != nil && !frame.afterDone {
			e.finalizeLookFrame(frame)
			return
		}
	}
}

func (e *Engine) finalizeLookFrame(frame *roomLookFrame) {
	if frame == nil || frame.afterDone {
		return
	}
	frame.afterDone = true
	e.renderRoomObjectDescriptions(frame.room)
	if sameRoomRef(e.CurrentRoomName(), frame.room) {
		e.executeCallback("_after_look")
	}
}

func (e *Engine) popLookFrame(frame *roomLookFrame) {
	for i := len(e.roomLookFrames) - 1; i >= 0; i-- {
		if e.roomLookFrames[i] == frame {
			e.roomLookFrames = append(e.roomLookFrames[:i], e.roomLookFrames[i+1:]...)
			return
		}
	}
}

// renderCurrentRoomWithLook prints the current room body using the standard
// look pipeline: _before_look -> room body -> auto descriptions -> _after_look.
func (e *Engine) renderCurrentRoomWithLook() bool {
	roomRef := e.CurrentRoomName()
	if strings.TrimSpace(roomRef) == "" {
		if v, ok := e.readKeyValue(e.getCurrentFilePath(), "$_room"); ok {
			roomRef = v
		}
	}
	if strings.TrimSpace(roomRef) == "" {
		return false
	}
	data, ok := e.getRoom(roomRef)
	if !ok {
		return false
	}

	e.flushActiveLookFrames()

	frame := &roomLookFrame{room: roomRef}
	e.roomLookFrames = append(e.roomLookFrames, frame)
	defer e.popLookFrame(frame)

	e.executeCallback("_before_look")
	if frame.afterDone || !sameRoomRef(e.CurrentRoomName(), roomRef) {
		return ok
	}

	e.SetScriptContext(roomRef, "")
	roomPath := e.roomNameToRoomPath(roomRef)
	if roomPath != "" {
		e.pushParseFile(roomPath, 1)
	}
	e.interpret(data)
	e.flowSignal = flowNone
	if roomPath != "" {
		e.popParseFile()
	}

	if !frame.afterDone {
		e.finalizeLookFrame(frame)
	}
	return ok
}

func (e *Engine) renderRoomObjectDescriptions(roomRef string) {
	describeRoom := e.GetConfigBool("_describe_room_objects", true)
	describeDropped := e.GetConfigBool("_describe_dropped_objects", false)
	if !describeRoom && !describeDropped {
		return
	}
	parent := "#" + strings.TrimSuffix(extractRoomName(roomRef), ".if")
	if !sameRoomRef(e.CurrentRoomName(), roomRef) {
		return
	}
	state := e.loadLocationState()
	children := e.objectChildBases(parent, state)
	candidates := make([]string, 0, len(children))
	for _, child := range children {
		if e.isActivePlayer(child) || isAnyPlayerHolderParent(child) {
			continue
		}
		if describeRoom {
			candidates = append(candidates, child)
			continue
		}
		if describeDropped && e.objectMovedBase(child, state) {
			candidates = append(candidates, child)
		}
	}
	if len(candidates) == 0 {
		return
	}
	e.printlnOut()
	for _, child := range candidates {
		before := e.outputCount()
		target, ok := e.objectDescriptionTargetFromBase(child)
		if ok && target.section != "" {
			e.interpretObjectSection(target.section, target.ctxRoom, target.canonical)
		}
		if e.outputCount() == before {
			e.printlnOut(e.displayNameForObjectBaseKey(child))
		}
	}
}
