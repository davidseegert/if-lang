package engine

import (
	"path/filepath"
)

func (e *Engine) RegisterUserCommands() {
	e.registerWord("mud_login", func(e *Engine) {
		username := e.stackPopString()
		password := e.stackPopString()

		if !e.MudMode {
			e.i18nError(ErrorMudModeRequired)
			return
		}

		if e.CurrentUser() != "" {
			e.i18nError(ErrorAlreadyLoggedIn, e.CurrentUser())
			return
		}

		if e.AuthenticateUser(username, password) {
			e.SetCurrentUser(username)
			e.clearStack() // Start fresh for the new user
			e.i18n(UserLoggedIn, username)

			// Initialize state if valid room not present
			// Or just let gameLoop handle it.
			// Ideally we ensure they are in a valid room.
			roomRef, ok := e.readKeyValue(e.getCurrentFilePath(), "$_room")
			var data string
			var roomOk bool

			if ok && roomRef != "" {
				// Try to load saved room
				// roomRef is usually #roomName
				// e.getRoom expects roomName. If we pass #name, it works as roomNameToRoomPath handles it.
				data, roomOk = e.getRoom(roomRef)
			}

			if !roomOk {
				// Fallback to main
				if roomRef != "" {
					e.printfOut("Error: Saved room %s not found. Resetting to main.\n", roomRef)
				}
				roomRef = "#_main"
				e.writeKeyValue(e.getCurrentFilePath(), "$_room", roomRef)
				data, _ = e.getRoom(roomRef)
			}

			roomPath := e.roomNameToRoomPath(roomRef)
			if roomPath == "" {
				// Should not happen if logic above is correct
				roomPath = filepath.Join(e.getRoomsPath(), "_main.if")
			}

			e.pushParseFile(roomPath, 1)
			e.SetScriptContext(roomRef, "") // Set context so room is active
			e.interpret(data)
			e.flowSignal = flowNone
			e.popParseFile()
		} else {
			e.i18nError(ErrorLoginFailed)
		}
	})

	e.registerWord("mud_create_user", func(e *Engine) {
		username := e.stackPopString()
		password := e.stackPopString()

		if !e.MudMode {
			e.i18nError(ErrorMudModeRequired)
			return
		}

		err := e.CreateUser(username, password)
		if err != nil {
			e.i18nError(ErrorUserCreationFailure, err.Error())
		} else {
			e.i18n(UserCreated, username)

			// Initialize the user's save file immediately
			// We need to temporarily act as this user to write to their file
			originalUser := e.CurrentUser()
			e.SetCurrentUser(username)
			e.writeKeyValue(e.getCurrentFilePath(), "$_room", "#_main")
			e.SetCurrentUser(originalUser) // Restore for now?
			// Wait, create_user does NOT log them in automatically in the script?
			// The script shows: : create_user $username $password
			// Should it log them in?
			// Usually scripts do: create_user ... then login ...
			// If I transition here, it might be confusing if we revert CurrentUser.
			// Let's check the script again.
		}
	})

	e.registerWord("mud_logout", func(e *Engine) {
		if !e.MudMode {
			e.i18nError(ErrorMudModeRequired)
			return
		}

		if e.CurrentUser() == "" {
			e.i18nError(ErrorNotLoggedIn)
			return
		}

		// State is auto-saved to <username>.if, so no explicit save needed.

		username := e.CurrentUser()
		e.SetCurrentUser("")
		e.clearStack() // Clear stack when logging out
		e.i18n(UserLoggedOut, username)

		// Reset state?
		// e.initNewGame() ?
		// If we logout, we should probably reset to main menu or login screen.
		// For now simple logout.
	})

	e.registerWord("mud_change_password", func(e *Engine) {
		oldPass := e.stackPopString()
		newPass := e.stackPopString()

		if !e.MudMode {
			e.i18nError(ErrorMudModeRequired)
			return
		}

		if e.CurrentUser() == "" {
			e.i18nError(ErrorNotLoggedIn)
			return
		}

		err := e.ChangePassword(e.CurrentUser(), oldPass, newPass)
		if err != nil {
			e.i18nError(ErrorPasswordChangeFailed, err.Error())
		} else {
			e.i18n(PasswordChanged)
		}
	})

	e.registerWord("mud_delete_user", func(e *Engine) {
		targetUser := e.stackPopString()

		if !e.MudMode {
			e.i18nError(ErrorMudModeRequired)
			return
		}

		// Only admin or self?
		// For now let anyone delete themselves? Or admin?
		// Requirement: "delete_user <username>"
		// If prompt logic: usually implies self or admin.
		// Let's assume we can only delete SELF for safety unless we have admin roles (not implemented).
		// OR: just implement as functional command and rely on script to control access (e.g. asking password first).

		if !e.AuthenticateUser(e.CurrentUser(), "") { // Hacky check? No.
			// Let's assume script handles auth/confirmation.
			// Just delete logic here.
		}

		// Actually, standard is: verify password or be logged in.
		// If I am logged in as "david", can I delete "peter"? Probably not.
		if e.CurrentUser() != targetUser {
			e.printfOut("Error: You can only delete your own user.\n")
			return
		}

		// Delete user file
		userPath := e.getUserFilePath(targetUser)
		if err := e.Storage.Delete(userPath); err != nil {
			e.printfOut("Error deleting user: %v\n", err)
			return
		}

		// Delete save file
		savePath := filepath.Join(e.getGameSaveFolderPath(), targetUser+".if")
		e.Storage.Delete(savePath) // Ignore error if not exists

		e.printfOut("User %s deleted.\n", targetUser)
		e.SetCurrentUser("") // Logout
	})

	e.registerWord("mud_change_username", func(e *Engine) {
		newUsername := e.stackPopString()

		if !e.MudMode {
			e.i18nError(ErrorMudModeRequired)
			return
		}

		if e.CurrentUser() == "" {
			e.i18nError(ErrorNotLoggedIn)
			return
		}

		if !validateUsername(newUsername) {
			e.printfOut("Invalid username.\n")
			return
		}

		// Check if new exists
		if _, err := e.loadUserHash(newUsername); err == nil {
			e.printfOut("Username already taken.\n")
			return
		}

		// Load current user hash
		currentHash, err := e.loadUserHash(e.CurrentUser())
		if err != nil {
			e.printfOut("Error loading user: %v\n", err)
			return
		}

		// Create new user with same hash
		// We use os.WriteFile directly or modify CreateUser?
		// CreateUser checks existence, which we did.
		// CreateUser is available.
		err = e.CreateUser(newUsername, currentHash)
		if err != nil {
			e.printfOut("Error saving new user: %v\n", err)
			return
		}

		// Rename save file
		oldUsername := e.CurrentUser()
		oldSavePath := filepath.Join(e.getGameSaveFolderPath(), oldUsername+".if")
		newSavePath := filepath.Join(e.getGameSaveFolderPath(), newUsername+".if")
		e.Storage.Rename(oldSavePath, newSavePath)

		// Delete old user file
		e.Storage.Delete(e.getUserFilePath(oldUsername))

		e.SetCurrentUser(newUsername)
		e.printfOut("Username changed to %s.\n", newUsername)
		e.i18n(UserLoggedIn, newUsername)

		// Update session if needed? The engine instance holds CurrentUser, which is updated.
	})
}
