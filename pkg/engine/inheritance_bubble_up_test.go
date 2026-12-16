package engine

import (
	"strings"
	"testing"
)

func TestInheritanceBubbleUpResolution(t *testing.T) {
	e, mockIO := setupTempGame(t, map[string]string{
		"variables.if": `$ g_shared "GLOBAL_SHARED"
$ g_only "GLOBAL_ONLY"
`,
		"objects/grandparent.if": `@ grandparent
	$ tier "GRANDPARENT"
	$ gp_only "GP_ONLY"
	$ shared_flag "FROM_GP"
	$ can_pull true
	& inherited_temp "TEMP_FROM_GP"
	& overridden_temp "TEMP_GP_BASE"

	! inspect_inherited
		INHERITED tier $tier gp $gp_only shared $shared_flag room $room_only g $g_only gshared $g_shared

	! set_inherited
		: set $gp_only "CHILD_MODIFIED_GP"
		: set $room_only "OBJ_MODIFIED_ROOM"
		: set $g_only "OBJ_MODIFIED_GLOBAL"
		UPDATED_FROM_INHERITED

	? = $can_pull true
		! pull
			PULLED tier $tier
`,
		"objects.if": `@ parent < grandparent
	$ tier "PARENT"
	$ p_only "PARENT_ONLY"
	& inherited_temp "TEMP_FROM_PARENT"
`,
		"objects/global_child.if": `@ globalchild < parent
	This is globalchild tier $tier gp $gp_only
	$ own_var "GLOBAL_CHILD_OWN"
	! check_global_child
		GLOBAL_CHILD own $own_var tier $tier p $p_only gp $gp_only
	! bump_global_child
		: set $gp_only "GLOBAL_CHILD_MODIFIED"
`,
		"rooms/_main.if": `Main Room
$ room_only "ROOM_ONLY"
$ g_shared "ROOM_SHADOWS_GLOBAL"

@ oakchair < parent
	An oak chair tier $tier gp $gp_only temp &inherited_temp
	$ tier "OAK"

	! check_oak
		OAK tier $tier p $p_only gp $gp_only room $room_only g $g_only

	! check_oak_obj_syntax
		OAK_OBJ self @oakchair$gp_only sib @pinechair$gp_only glob @globalchild$gp_only exp_gp @@grandparent$gp_only exp_room #_main@oakchair$tier

@ pinechair < parent
	A pine chair tier $tier gp $gp_only
	$ can_pull false

! check_room
	ROOM oak_tier @oakchair$tier oak_gp @oakchair$gp_only pine_gp @pinechair$gp_only gc_gp @globalchild$gp_only

! mutate_gp
	: set @@grandparent$gp_only "GP_UPDATED"

! mutate_oak_via_obj
	: set @oakchair$gp_only "OAK_VIA_OBJ"

! mutate_pine_via_room
	: set #_main@pinechair$gp_only "PINE_VIA_ROOM"

! mutate_gc_via_obj
	: set @globalchild$p_only "GC_P_UPDATED"

! go_other
	: goto #other
`,
		"rooms/other.if": `Other Room
OTHER oak_tier #_main@oakchair$tier oak_gp #_main@oakchair$gp_only pine_gp #_main@pinechair$gp_only gc_p @@globalchild$p_only g_only $g_only
@ solo < grandparent
	Solo temp &inherited_temp ov &overridden_temp
	& overridden_temp "TEMP_SOLO_OWN"
`,
	})

	e.initNewGame()
	room, ok := e.loadRoomAbstraction("#_main", true)
	if !ok {
		t.Fatalf("failed to load _main")
	}

	run := func(cmd string) string {
		e.seedTempVariables(room)
		mockIO.Output = nil
		e.parseInputAbstraction(cmd, room)
		e.ClearTempVariables()
		return strings.Join(mockIO.Output, "")
	}

	// 1. Multi-level bubble-up read in child's own command and inherited command
	if out := run("check_oak oakchair"); !strings.Contains(out, "OAK tier OAK p PARENT_ONLY gp GP_ONLY room ROOM_ONLY g GLOBAL_ONLY") {
		t.Fatalf("check_oak unexpected: %q", out)
	}
	if out := run("inspect_inherited oakchair"); !strings.Contains(out, "INHERITED tier OAK gp GP_ONLY shared FROM_GP room ROOM_ONLY g GLOBAL_ONLY gshared ROOM_SHADOWS_GLOBAL") {
		t.Fatalf("inspect_inherited oakchair unexpected: %q", out)
	}
	if out := run("inspect_inherited pinechair"); !strings.Contains(out, "INHERITED tier PARENT gp GP_ONLY shared FROM_GP room ROOM_ONLY g GLOBAL_ONLY gshared ROOM_SHADOWS_GLOBAL") {
		t.Fatalf("inspect_inherited pinechair unexpected: %q", out)
	}

	// 2. Single-word object description lookup uses child room + inherited vars + inherited temp vars
	if out := run("oakchair"); !strings.Contains(out, "An oak chair tier OAK gp GP_ONLY temp TEMP_FROM_PARENT") {
		t.Fatalf("oakchair description unexpected: %q", out)
	}

	// 3. Guard (?) on inherited command evaluates in child context
	if out := run("pull oakchair"); !strings.Contains(out, "PULLED tier OAK") {
		t.Fatalf("pull oakchair should succeed: %q", out)
	}
	if out := run("pull pinechair"); strings.Contains(out, "PULLED") {
		t.Fatalf("pull pinechair should be blocked by pinechair's $can_pull=false, got: %q", out)
	}

	// 4. @obj$var, @@obj$var, #room@obj$var reads with inheritance
	if out := run("check_room"); !strings.Contains(out, "ROOM oak_tier OAK oak_gp GP_ONLY pine_gp GP_ONLY gc_gp GP_ONLY") {
		t.Fatalf("check_room unexpected: %q", out)
	}
	if out := run("check_oak_obj_syntax oakchair"); !strings.Contains(out, "OAK_OBJ self GP_ONLY sib GP_ONLY glob GP_ONLY exp_gp GP_ONLY exp_room OAK") {
		t.Fatalf("check_oak_obj_syntax unexpected: %q", out)
	}

	// 5. Parent mutation via @@grandparent$gp_only propagates to unmodified children
	run("mutate_gp")
	if out := run("check_room"); !strings.Contains(out, "ROOM oak_tier OAK oak_gp GP_UPDATED pine_gp GP_UPDATED gc_gp GP_UPDATED") {
		t.Fatalf("parent mutation did not propagate: %q", out)
	}

	// 6. Copy-on-write via : set inside inherited command isolates child from parent & sibling
	if out := run("set_inherited oakchair"); !strings.Contains(out, "UPDATED_FROM_INHERITED") {
		t.Fatalf("set_inherited failed: %q", out)
	}
	if out := run("check_room"); !strings.Contains(out, "ROOM oak_tier OAK oak_gp CHILD_MODIFIED_GP pine_gp GP_UPDATED gc_gp GP_UPDATED") {
		t.Fatalf("copy-on-write failed or leaked: %q", out)
	}

	// 7. Writes via @obj$var, #room@obj$var, and global child copy-on-write
	run("mutate_oak_via_obj")
	run("mutate_pine_via_room")
	run("mutate_gc_via_obj")
	if out := run("go_other"); !strings.Contains(out, "OTHER oak_tier OAK oak_gp OAK_VIA_OBJ pine_gp PINE_VIA_ROOM gc_p GC_P_UPDATED g_only OBJ_MODIFIED_GLOBAL") {
		t.Fatalf("other room check unexpected: %q", out)
	}
	otherRoom, ok := e.loadRoomAbstraction("#other", true)
	if !ok {
		t.Fatalf("failed to load #other")
	}
	e.seedTempVariables(otherRoom)
	mockIO.Output = nil
	e.parseInputAbstraction("solo", otherRoom)
	e.ClearTempVariables()
	if out := strings.Join(mockIO.Output, ""); !strings.Contains(out, "Solo temp TEMP_FROM_GP ov TEMP_SOLO_OWN") {
		t.Fatalf("solo temp override unexpected: %q", out)
	}
}

func TestInheritanceCycleSafety(t *testing.T) {
	e, mockIO := setupTempGame(t, map[string]string{
		"objects/a.if": `@ a < b
	! ping
		PONG
`,
		"objects/b.if": `@ b < a
	$ x 1
`,
		"rooms/_main.if": `Main
@ item < a
	$ own 7
	! check
		$own $missing
`,
	})
	e.initNewGame()
	room, _ := e.loadRoomAbstraction("#_main", true)

	mockIO.Output = nil
	e.parseInputAbstraction("ping item", room)
	out := strings.Join(mockIO.Output, "")
	if !strings.Contains(out, "PONG") {
		t.Fatalf("expected PONG despite parent cycle, got %q", out)
	}

	mockIO.Output = nil
	e.parseInputAbstraction("unknown_cmd item", room)

	mockIO.Output = nil
	e.parseInputAbstraction("check item", room)
	out = strings.Join(mockIO.Output, "")
	if !strings.Contains(out, "7") || !strings.Contains(out, "ERROR") {
		t.Fatalf("expected '7' and 'ERROR' on missing cyclic var, got %q", out)
	}
}

func TestInheritedSelfObjectTakeDrop(t *testing.T) {
	e, mockIO := setupTempGame(t, map[string]string{
		"objects/takeable.if": `@ takeable
	! take
		? not player_has $_object
			: player_take $_object
			TOOK $_object amt $_amount taken $_taken loc $_location
		~
			ALREADY $_object amt $_amount
	! drop
		? player_has $_object
			: player_drop $_object
			DROPPED $_object amt $_amount loc $_location
		~
			NOT_HELD $_object
	! use
		? player_has $_object
			: player_use $_object
			USED $_object amt $_amount
	! check_self
		SELF $_object amt $_amount taken $_taken
`,
		"objects/gem.if": `@ gem < takeable
	A sparkling gem.
`,
		"rooms/_main.if": `Main
@ cup < takeable
	A silver cup.
@ mug < takeable
	A clay mug.
! show_gem
	: object_show @gem
	GEM_SHOWN
! inv
	: player_inventory_print
! go_other
	: goto #other
! ro_test
	: set $_object @cup
! outside_obj
	: print $_object
`,
		"rooms/other.if": `Other
In Other.
! go_main
	: goto #_main
`,
	})

	e.initNewGame()
	room, ok := e.loadRoomAbstraction("#_main", true)
	if !ok {
		t.Fatalf("failed to load #_main")
	}

	run := func(cmd string) string {
		curRoomRef, _ := e.readKeyValue(e.getCurrentFilePath(), "$_room")
		curRoom, _ := e.loadRoomAbstraction(curRoomRef, true)
		e.seedTempVariables(curRoom)
		mockIO.Output = nil
		e.parseInputAbstraction(cmd, curRoom)
		e.ClearTempVariables()
		return strings.Join(mockIO.Output, "")
	}

	// Before taking: bare $_amount=0, $_taken=false, no phantom @takeable
	if out := run("check_self cup"); !strings.Contains(out, "SELF @cup amt 0 taken false") {
		t.Fatalf("check_self cup before take unexpected: %q", out)
	}

	// Take cup & gem via inherited takeable handler (not mug)
	if out := run("take cup"); !strings.Contains(out, "TOOK @cup amt 1 taken true loc _inventory") {
		t.Fatalf("take cup unexpected: %q", out)
	}
	if out := run("take cup"); !strings.Contains(out, "ALREADY @cup amt 1") {
		t.Fatalf("second take cup unexpected: %q", out)
	}
	run("show_gem")
	if out := run("take gem"); !strings.Contains(out, "TOOK @gem amt 1 taken true loc _inventory") {
		t.Fatalf("take gem unexpected: %q", out)
	}

	// Inventory has cup and gem, NOT mug or phantom @takeable
	invOut := run("inv")
	if !strings.Contains(invOut, "cup") || !strings.Contains(invOut, "gem") || strings.Contains(invOut, "takeable") || strings.Contains(invOut, "mug") {
		t.Fatalf("unexpected inventory: %q", invOut)
	}

	// Move to #other and drop gem via inherited handler -> lands in #other!
	run("go_other")
	if out := run("drop gem"); !strings.Contains(out, "DROPPED @gem amt 0 loc #other") {
		t.Fatalf("drop gem in #other unexpected: %q", out)
	}
	// Use cup in #other -> amt 0
	if out := run("use cup"); !strings.Contains(out, "USED @cup amt 0") {
		t.Fatalf("use cup unexpected: %q", out)
	}

	// Read-only protection & outside-object behavior
	// ro_test/outside_obj are #_main room commands: return there first.
	_ = room
	_ = run("go_main")
	if out := run("ro_test"); !strings.Contains(out, "ERROR") {
		t.Fatalf("expected read-only error on : set $_object, got %q", out)
	}
	if out := run("outside_obj"); !strings.Contains(out, "ERROR") {
		t.Fatalf("expected ERROR for $_object outside object context, got %q", out)
	}
}
