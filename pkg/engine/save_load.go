package engine

import (
	"fmt"
	"path/filepath"
	"strings"
	"time"
)

func (e *Engine) saveGame(saveName string) {
	if e.MudMode {
		disabledMsg, ok := e.GetConfigOk("_message_mud_disabled")
		if ok && strings.TrimSpace(disabledMsg) != "" {
			if strings.Contains(disabledMsg, "%s") {
				e.printfOut(disabledMsg+"\n", "save")
			} else {
				e.TempVariables["_command"] = "save"
				e.runConfigMessage("_message_mud_disabled")
			}
		}
		return
	}

	if saveName == "" {
		saveName = time.Now().Format("2006-01-02_15.04.05")
	}

	// Flush state cache to disk before backing up
	if err := e.FlushState(); err != nil {
		e.i18nError(ErrorSave, err)
		return
	}

	src := e.getCurrentFilePath()
	dest := filepath.Join(e.getGameSaveFolderPath(), saveName+".if")

	data, err := e.Storage.Read(src)
	if err != nil {
		e.i18nError(ErrorSave, err)
		return
	}
	if err := e.Storage.Write(dest, data); err != nil {
		e.i18nError(ErrorSave, err)
	} else {
		e.i18n(ConfirmSave, dest)
	}
}

func (e *Engine) loadGame(saveName string) {
	if e.MudMode {
		disabledMsg, ok := e.GetConfigOk("_message_mud_disabled")
		if ok && strings.TrimSpace(disabledMsg) != "" {
			if strings.Contains(disabledMsg, "%s") {
				e.printfOut(disabledMsg+"\n", "load")
			} else {
				e.TempVariables["_command"] = "load"
				e.runConfigMessage("_message_mud_disabled")
			}
		}
		return
	}

	src := filepath.Join(e.getGameSaveFolderPath(), saveName+".if")
	dest := e.getCurrentFilePath()

	if !e.Storage.Exists(src) {
		e.i18nError(ErrorLoad, fmt.Errorf("save file not found: %s", src))
		return
	}

	data, err := e.Storage.Read(src)
	if err != nil {
		e.i18nError(ErrorLoad, err)
		return
	}
	if err := e.Storage.Write(dest, data); err != nil {
		e.i18nError(ErrorLoad, err)
		return
	}
	e.i18n(ConfirmLoad, src)

	// Invalidate state cache
	e.mu.Lock()
	e.stateCache = nil
	e.isDirty = false
	e.mu.Unlock()

	// Execute onLoad callback in global context
	oldRoom := e.CurrentRoomName()
	oldObj := e.CurrentObjectName
	e.SetScriptContext("", "")
	e.executeCallback("on_load")
	e.SetScriptContext(oldRoom, oldObj)
	e.syncPendingChoiceUI()
}
