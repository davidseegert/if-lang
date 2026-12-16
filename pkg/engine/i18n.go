package engine

import (
	"embed"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"

	"seegert.org/interactive-fiction/pkg/diag"
)

//go:embed i18n/*
var embeddedI18n embed.FS

func (e *Engine) setLanguage(lang string) {
	e.CurrentLanguage = lang
}

func (e *Engine) loadAndSetLanguage(langCode string) {
	// e.Translations is already created in NewEngine
	e.CurrentLanguage = strings.ToUpper(langCode)

	e.loadLanguage(strings.ToLower(langCode))
	// Always load English as a fallback if not already loaded
	if !strings.EqualFold(e.CurrentLanguage, "en") {
		e.loadLanguage("en")
	}
}

func (e *Engine) loadLanguage(langCode string) {
	filePath := filepath.Join(e.I18nDir, fmt.Sprintf("%s.json", langCode))
	content, err := e.Storage.Read(filePath)
	if err != nil {
		// Fallback to embedded file
		// embed always uses forward slashes
		embeddedPath := "i18n/" + langCode + ".json"
		content, err = embeddedI18n.ReadFile(embeddedPath)
		if err != nil {
			return
		}
	}

	var langTranslations map[i18nKey]string
	err = json.Unmarshal(content, &langTranslations)
	if err != nil {
		return
	}

	for key, value := range langTranslations {
		if _, ok := e.Translations[key]; !ok {
			e.Translations[key] = make(map[string]string)
		}
		e.Translations[key][strings.ToUpper(langCode)] = value
	}
}

func (e *Engine) getTranslation(key i18nKey, args ...interface{}) string {
	if keyTranslations, ok := e.Translations[key]; ok {
		if translation, ok := keyTranslations[e.CurrentLanguage]; ok {
			return fmt.Sprintf(translation, args...)
		}
		if translation, ok := keyTranslations["EN"]; ok {
			return fmt.Sprintf(translation, args...)
		}
	}
	// Fallback if no translation found: Return the key itself
	if len(args) > 0 {
		return fmt.Sprintf("%s %v", key, args)
	}
	return string(key)
}

func (e *Engine) i18n(key i18nKey, args ...interface{}) {
	e.printlnOut(e.getTranslation(key, args...))
}

func (e *Engine) i18nError(key i18nKey, args ...interface{}) {
	if e.quietVarErrors && (key == ErrorVariableNotDefined || key == ErrorVariableDoesNotExist) {
		return
	}
	msg := e.getTranslation(key, args...)

	if len(e.ParseFileStack) == 0 {
		e.printlnOut(msg)
		return
	}

	// Use ParseFileStack instead of global contextStack

	// Display error header
	e.printfOut("\n\n%s\n\n", msg)

	// Determine file and line to show. If we are currently parsing a file (ParseFileStack not empty),
	// use the *current* parser state, not necessarily the *pushed* state from the stack.
	// Wait, ParseFileStack stores the *previous* context.
	// The *active* context is in e.CurrentParseFile, e.CurrentLine, etc.
	// But those are reset on pop.
	// If `i18nError` is called during `interpret`, e.CurrentParseFile is correct.
	// The ParseFileStack contains parent calls.
	// The original code used `e.ParseFileStack[len(e.ParseFileStack)-1]` which is the PARENT?
	// pushParseFile pushes OLD state.
	// So e.ParseFileStack has the PREVIOUS file.
	// The CURRENT file is e.CurrentParseFile.
	// So we should use e.CurrentParseFile for the immediate error?
	// Yes. But if we are in a sub-process that didn't set current context well...
	// `interpret` loop sets `e.setParseFileLine` on every line.
	// So `e.CurrentLine` should be accurate.

	file := e.CurrentParseFile
	line := e.CurrentLine
	startCol := e.CurrentStartCol
	endCol := e.CurrentEndCol

	// If current is empty (e.g. top level), try stack?
	if file == "" && len(e.ParseFileStack) > 0 {
		// Fallback to parent
		ctx := e.ParseFileStack[len(e.ParseFileStack)-1]
		file = ctx.File
		line = ctx.Line
		startCol = ctx.StartCol
		endCol = ctx.EndCol
	}

	if file == "" {
		e.printlnOut(msg)
		return
	}

	e.printfOut("\t%s:%d:%d\n", file, line, startCol)

	// Display source line
	e.displaySourceWithUnderline(file, line, startCol, endCol)

	e.printlnOut()
}

func (e *Engine) displaySourceWithUnderline(file string, lineNum, startCol, endCol int) {
	data, err := e.ReadGameFile(file)
	if err != nil {
		return
	}
	if snippet := diag.FormatSnippet(data, lineNum, startCol, endCol); snippet != "" {
		e.printfOut("\n%s", snippet)
	}
}
