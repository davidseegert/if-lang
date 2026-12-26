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
			e.i18nError(ErrorAlreadyLoggedIn, e.CurrentDisplayName())
			return
		}

		if e.AuthenticateUser(username, password) {
			if term, ok := e.Mud.(SessionTerminator); ok {
				term.TerminateUserSessions(username, e.SessionID)
			}
			e.SetCurrentUser(username)
			e.clearStack() // Start fresh for the new user
			e.i18n(UserLoggedIn, e.CurrentDisplayName())

			// Initialize state if valid room not present
			// Or just let gameLoop handle it.
			// Ideally we ensure they are in a valid room.
			roomRef, ok := e.readKeyValue(e.getCurrentFilePath(), "$_room")
			roomOk := false

			if ok && roomRef != "" {
				// Try to load saved room
				// roomRef is usually #roomName
				// e.getRoom expects roomName. If we pass #name, it works as roomNameToRoomPath handles it.
				_, roomOk = e.getRoom(roomRef)
			}

			if !roomOk {
				// Fallback to main
				if roomRef != "" {
					e.printfOut("Error: Saved room %s not found. Resetting to main.\n", roomRef)
				}
				roomRef = "#_main"
				e.writeKeyValue(e.getCurrentFilePath(), "$_room", roomRef)
			}
			e.writeKeyValue(e.getCurrentFilePath(), defaultPlayerBase+"$_location", roomRef)

			e.SetScriptContext(roomRef, "") // Set context so room is active
			e.flushActiveLookFrames()
			e.renderCurrentRoomWithLook()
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
			e.writeKeyValue(e.getCurrentFilePath(), defaultPlayerBase+"$_location", "#_main")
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
		e.onPlayerReleaseShared(e.CurrentUser())

		displayName := e.CurrentDisplayName()
		e.SetCurrentUser("")
		e.clearStack() // Clear stack when logging out
		e.i18n(UserLoggedOut, displayName)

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
			// Refresh the account fingerprint so our own password change
			// does not revoke this active session.
			e.SetCurrentUser(e.CurrentUser())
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

		// Actually, standard is: verify password or be logged in.
		// If I am logged in as "david", can I delete "peter"? Probably not.
		targetCanonical, _, ok := normalizeUsername(targetUser)
		if !ok || e.CurrentUser() != targetCanonical {
			e.printfOut("Error: You can only delete your own user.\n")
			return
		}

		// Delete user file
		userPath := e.getUserFilePath(targetCanonical)
		if err := e.Storage.Delete(userPath); err != nil {
			e.printfOut("Error deleting user: %v\n", err)
			return
		}

		// Delete save file
		savePath := filepath.Join(e.getGameSaveFolderPath(), targetCanonical+".if")
		e.Storage.Delete(savePath) // Ignore error if not exists

		// Return any unique @* objects held by the deleted user to their authored defaults
		if store := e.sharedStore(); store != nil {
			store.UnsetSharedByValue(playerHolderPrefix + targetCanonical)
			e.releaseSharedActorControl(targetCanonical)
			_ = store.FlushSharedState()
		}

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

		oldUsername := e.CurrentUser()
		if err := e.RenameUser(oldUsername, newUsername); err != nil {
			e.printfOut("Error changing username: %v\n", err)
			return
		}

		e.SetCurrentUser(newUsername)
		e.printfOut("Username changed to %s.\n", e.CurrentDisplayName())
		e.i18n(UserLoggedIn, e.CurrentDisplayName())
	})
}
