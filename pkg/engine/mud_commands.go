package engine

import (
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
)

func (e *Engine) RegisterMudCommands() {
	e.registerWord("mud_say", func(e *Engine) {
		message := e.stackPopString()
		if !e.MudMode || e.Mud == nil {
			e.i18nError(ErrorMudModeRequired)
			return
		}

		if e.CurrentUser() == "" {
			e.i18nError(ErrorNotLoggedIn)
			return
		}

		// Broadcast to room
		e.Mud.Broadcast(e.CurrentRoomName(), fmt.Sprintf("%s says: %s", e.CurrentDisplayName(), message))
		e.printfOut("You say: %s\n", message)
	})

	e.registerWord("mud_emote", func(e *Engine) {
		message := e.stackPopString()
		if !e.MudMode || e.Mud == nil {
			e.i18nError(ErrorMudModeRequired)
			return
		}

		if e.CurrentUser() == "" {
			e.i18nError(ErrorNotLoggedIn)
			return
		}

		// Broadcast action
		e.Mud.Broadcast(e.CurrentRoomName(), fmt.Sprintf("%s %s", e.CurrentDisplayName(), message))
		e.printfOut("You %s\n", message)
	})

	e.registerWord("mud_broadcast", func(e *Engine) {
		message := e.stackPopString()
		if !e.MudMode || e.Mud == nil {
			e.i18nError(ErrorMudModeRequired)
			return
		}

		if e.CurrentUser() == "" {
			e.i18nError(ErrorNotLoggedIn)
			return
		}

		e.Mud.Broadcast(e.CurrentRoomName(), message)
	})

	e.registerWord("mud_give", func(e *Engine) {
		targetUser := e.stackPopString()
		item := e.stackPopObject()
		amount := e.stackPopInteger()

		if !e.MudMode || e.Mud == nil {
			e.i18nError(ErrorMudModeRequired)
			return
		}

		if e.CurrentUser() == "" {
			e.i18nError(ErrorNotLoggedIn)
			return
		}

		if amount <= 0 {
			e.printfOut("Amount must be greater than 0.\n")
			return
		}

		// 1. Check if we have enough of the item
		if !e.playerHasAmount(item, amount) {
			e.printfOut("You don't have enough %s.\n", item)
			return
		}

		// 2. Check if target user is in the room
		players := e.Mud.GetPlayersInRoom(e.CurrentRoomName())
		found := false
		for _, p := range players {
			if strings.EqualFold(p, targetUser) {
				found = true
				break
			}
		}
		if !found {
			e.printfOut("User %s is not here.\n", targetUser)
			return
		}

		targetCanonical, targetDisplay, ok := normalizeUsername(targetUser)
		if !ok {
			e.printfOut("User %s is not here.\n", targetUser)
			return
		}
		if targetCanonical == e.CurrentUser() {
			e.printlnOut("You can't give items to yourself.")
			return
		}

		// 3. Transfer the item
		baseKey := e.getObjectStateKey(item)
		if store := e.sharedStore(); store != nil && e.isSharedObjectBase(baseKey) {
			if amount != 1 {
				e.printfOut("You can only give 1 of a unique shared object.\n")
				return
			}
			store.WriteSharedKeyValue(baseKey+"$_location", playerHolderPrefix+targetCanonical)
			store.WriteSharedKeyValue(baseKey+"$_amount", "1")
		} else {
			e.updateInventory(item, -amount)

			// Determine target file path
			targetPath := filepath.Join(e.getGameSaveFolderPath(), targetCanonical+".if")

			if err := e.updateFileInventory(targetPath, item, amount); err != nil {
				e.printfOut("Error giving item: %v\n", err)
				// Rollback
				e.updateInventory(item, amount)
				return
			}
		}

		if amount == 1 {
			e.printfOut("You gave %s to %s.\n", item, targetDisplay)
			e.Mud.Broadcast(e.CurrentRoomName(), fmt.Sprintf("%s gave %s to %s.", e.CurrentDisplayName(), item, targetDisplay))
		} else {
			e.printfOut("You gave %d %s to %s.\n", amount, item, targetDisplay)
			e.Mud.Broadcast(e.CurrentRoomName(), fmt.Sprintf("%s gave %d %s to %s.", e.CurrentDisplayName(), amount, item, targetDisplay))
		}
	})

	e.registerWord("mud_online", func(e *Engine) {
		if !e.MudMode || e.Mud == nil {
			e.i18nError(ErrorMudModeRequired)
			return
		}
		players := e.Mud.GetAllOnlineUsers()
		e.printfOut("Online users: %s\n", strings.Join(players, ", "))
	})

	e.registerWord("mud_players_here", func(e *Engine) {
		if !e.MudMode || e.Mud == nil {
			e.i18nError(ErrorMudModeRequired)
			return
		}
		players := e.Mud.GetPlayersInRoom(e.CurrentRoomName())
		var others []string
		for _, p := range players {
			if strings.EqualFold(p, e.CurrentUser()) || strings.EqualFold(p, e.CurrentDisplayName()) {
				continue
			}
			others = append(others, p)
		}
		for i := len(others) - 1; i >= 0; i-- {
			e.stackPushString(others[i])
		}
	})

	e.registerWord("mud_whisper", func(e *Engine) {
		targetUser := e.stackPopString()
		message := e.stackPopString()

		if !e.MudMode || e.Mud == nil {
			e.i18nError(ErrorMudModeRequired)
			return
		}

		if e.CurrentUser() == "" {
			e.i18nError(ErrorNotLoggedIn)
			return
		}

		// Check if target is online
		players := e.Mud.GetAllOnlineUsers()
		found := false
		for _, p := range players {
			if strings.EqualFold(p, targetUser) {
				found = true
				break
			}
		}

		if !found {
			e.printfOut("User %s is not online.\n", targetUser)
			return
		}

		// Send private payload
		// Format: "User whispers: message"
		e.Mud.SendToUser(targetUser, fmt.Sprintf("%s whispers: %s", e.CurrentDisplayName(), message))
		e.printfOut("You whisper to %s: %s\n", targetUser, message)
	})
}

// Helper to update another user's inventory file
func (e *Engine) updateFileInventory(filePath, itemName string, change int) error {
	// Replicating updateInventory logic but for arbitrary file
	// Note: duplication of business logic from scripting.go
	//Ideally refactor updateInventory to take a path/state map

	baseKey := e.getObjectStateKey(itemName)
	amountKey := baseKey + "$_amount"
	locationKey := baseKey + "$_location"

	val, ok := e.readKeyValue(filePath, amountKey) // Read from THEIR file
	currentVal := 0
	if ok {
		var err error
		currentVal, err = strconv.Atoi(val)
		if err != nil {
			currentVal = 0
		}
	}

	newVal := currentVal + change
	if newVal < 0 {
		newVal = 0
	}

	e.writeKeyValue(filePath, amountKey, strconv.Itoa(newVal))
	if change > 0 {
		e.writeKeyValue(filePath, locationKey, defaultPlayerBase)
	}
	return nil
}
