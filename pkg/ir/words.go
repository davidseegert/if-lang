package ir

import (
	"fmt"
	"strings"

	"seegert.org/interactive-fiction/pkg/diag"
)

// WordParamType classifies an optional type constraint on a '^' word input variable.
type WordParamType uint8

const (
	WordParamAny     WordParamType = 0 // untyped &var
	WordParamNumber  WordParamType = 1 // <number&var> (integer or float)
	WordParamInteger WordParamType = 2 // <integer&var> / <int&var>
	WordParamFloat   WordParamType = 3 // <float&var> (integer or float; warns on Z-code)
	WordParamString  WordParamType = 4 // <string&var> / <text&var>
	WordParamBoolean WordParamType = 5 // <boolean&var> / <bool&var>
	WordParamRoom    WordParamType = 6 // <room&var>
	WordParamObject  WordParamType = 7 // <object&var>
	WordParamWord    WordParamType = 8 // <word&var>
)

// Label returns the human-readable type name matching Go engine diagnostics.
func (t WordParamType) Label() string {
	switch t {
	case WordParamNumber:
		return "Number"
	case WordParamInteger:
		return "Integer"
	case WordParamFloat:
		return "Number"
	case WordParamString:
		return "String"
	case WordParamBoolean:
		return "Boolean"
	case WordParamRoom:
		return "Room"
	case WordParamObject:
		return "Object"
	case WordParamWord:
		return "WordRef"
	default:
		return ""
	}
}

// WordParam represents one declared input variable on a '^ name ...' header.
type WordParam struct {
	VarName string
	Type    WordParamType
	Raw     string
	Span    diag.Span
}

// ParseWordParam parses a single '^' header parameter token: '&var' or '<type&var>'.
func ParseWordParam(tok string) (WordParam, bool) {
	if strings.HasPrefix(tok, "&") {
		name := tok[1:]
		if !isValidVariableIdentifier(name) {
			return WordParam{}, false
		}
		return WordParam{
			VarName: name,
			Type:    WordParamAny,
			Raw:     tok,
		}, true
	}
	if len(tok) >= 4 && strings.HasPrefix(tok, "<") && strings.HasSuffix(tok, ">") {
		inner := tok[1 : len(tok)-1]
		if inner == "" || strings.ContainsAny(inner, " \t\r\n:") {
			return WordParam{}, false
		}
		amp := strings.IndexByte(inner, '&')
		if amp <= 0 || amp >= len(inner)-1 {
			return WordParam{}, false
		}
		typeName := strings.ToLower(inner[:amp])
		varName := inner[amp+1:]
		if !isValidVariableIdentifier(varName) {
			return WordParam{}, false
		}
		var pt WordParamType
		switch typeName {
		case "number":
			pt = WordParamNumber
		case "integer", "int":
			pt = WordParamInteger
		case "float":
			pt = WordParamFloat
		case "string", "text":
			pt = WordParamString
		case "boolean", "bool":
			pt = WordParamBoolean
		case "room":
			pt = WordParamRoom
		case "object":
			pt = WordParamObject
		case "word":
			pt = WordParamWord
		default:
			return WordParam{}, false
		}
		return WordParam{
			VarName: varName,
			Type:    pt,
			Raw:     tok,
		}, true
	}
	return WordParam{}, false
}

// ParseWordHeader parses tokens of a '^' header line ('^ name ...' or '^name ...'),
// returning the word name, valid parsed parameters, whether a trailing '...' variadic marker
// is present, invalid parameter tokens, and duplicate variable names.
func ParseWordHeader(tokens []string) (name string, params []WordParam, variadic bool, invalid []string, duplicates []string) {
	if len(tokens) == 0 {
		return "", nil, false, nil, nil
	}
	paramStart := 1
	if tokens[0] == "^" {
		if len(tokens) >= 2 && !strings.HasPrefix(tokens[1], "'") {
			name = tokens[1]
			paramStart = 2
		} else {
			return "", nil, false, nil, nil
		}
	} else if strings.HasPrefix(tokens[0], "^") {
		name = tokens[0][1:]
		paramStart = 1
	} else {
		return "", nil, false, nil, nil
	}
	if name == "" {
		return "", nil, false, nil, nil
	}
	seen := make(map[string]bool)
	for i := paramStart; i < len(tokens); i++ {
		tok := tokens[i]
		if strings.HasPrefix(tok, "'") {
			break
		}
		if variadic {
			invalid = append(invalid, tok)
			continue
		}
		if tok == "..." {
			variadic = true
			continue
		}
		p, ok := ParseWordParam(tok)
		if !ok {
			invalid = append(invalid, tok)
			continue
		}
		if seen[p.VarName] {
			duplicates = append(duplicates, p.VarName)
			continue
		}
		seen[p.VarName] = true
		params = append(params, p)
	}
	return name, params, variadic, invalid, duplicates
}

// WordDef represents a '^ name' custom word definition.
type WordDef struct {
	Name     string
	Params   []WordParam
	Variadic bool
	Body     []Node
	Source   string
}

// WordTargetKind classifies a parsed word call or ~ reference.
type WordTargetKind uint8

const (
	WordTargetInvalid      WordTargetKind = iota
	WordTargetBare                        // name or ^name (bubble-up)
	WordTargetGlobal                      // ^^name (explicit global)
	WordTargetRoom                        // #room^name
	WordTargetObject                      // @obj^name
	WordTargetGlobalObject                // @@obj^name
	WordTargetRoomObject                  // #room@obj^name
)

type ParsedWordTarget struct {
	Kind     WordTargetKind
	Room     string // without '#'
	Obj      string // without '@'
	WordName string // lowercase word name
}

// ParseWordCallTarget parses an explicit word call token (^name, ^^name, #room^name,
// @obj^name, @@obj^name, #room@obj^name). Bare names without '^' return ok=false.
func ParseWordCallTarget(token string) (ParsedWordTarget, bool) {
	if !strings.Contains(token, "^") {
		return ParsedWordTarget{}, false
	}
	return parseWordTargetBody(token, false)
}

// ParseWordRefTarget parses a ~... word reference token (~name, ~^name, ~^^name,
// ~#room^name, ~@obj^name, ~@@obj^name, ~#room@obj^name).
func ParseWordRefTarget(token string) (ParsedWordTarget, bool) {
	if !strings.HasPrefix(token, "~") || len(token) < 2 {
		return ParsedWordTarget{}, false
	}
	return parseWordTargetBody(token[1:], true)
}

// IsWordRefToken reports whether tok is a ~... word reference literal.
func IsWordRefToken(tok string) bool {
	_, ok := ParseWordRefTarget(tok)
	return ok
}

func parseWordTargetBody(s string, allowBare bool) (ParsedWordTarget, bool) {
	if s == "" {
		return ParsedWordTarget{}, false
	}
	if strings.HasPrefix(s, "^^") {
		name := s[2:]
		if !isValidVariableIdentifier(name) {
			return ParsedWordTarget{}, false
		}
		return ParsedWordTarget{Kind: WordTargetGlobal, WordName: strings.ToLower(name)}, true
	}
	if strings.HasPrefix(s, "^") {
		name := s[1:]
		if !isValidVariableIdentifier(name) {
			return ParsedWordTarget{}, false
		}
		return ParsedWordTarget{Kind: WordTargetBare, WordName: strings.ToLower(name)}, true
	}
	if strings.HasPrefix(s, "@@") {
		caret := strings.IndexByte(s, '^')
		if caret <= 2 {
			return ParsedWordTarget{}, false
		}
		obj := s[2:caret]
		name := s[caret+1:]
		if obj == "" || strings.ContainsAny(obj, "@#$^~") || !isValidVariableIdentifier(name) {
			return ParsedWordTarget{}, false
		}
		return ParsedWordTarget{Kind: WordTargetGlobalObject, Obj: obj, WordName: strings.ToLower(name)}, true
	}
	if strings.HasPrefix(s, "@") {
		caret := strings.IndexByte(s, '^')
		if caret <= 1 {
			return ParsedWordTarget{}, false
		}
		obj := s[1:caret]
		name := s[caret+1:]
		if obj == "" || strings.ContainsAny(obj, "@#$^~") || !isValidVariableIdentifier(name) {
			return ParsedWordTarget{}, false
		}
		return ParsedWordTarget{Kind: WordTargetObject, Obj: obj, WordName: strings.ToLower(name)}, true
	}
	if strings.HasPrefix(s, "#") {
		caret := strings.IndexByte(s, '^')
		if caret <= 1 {
			return ParsedWordTarget{}, false
		}
		prefix := s[1:caret]
		name := s[caret+1:]
		if !isValidVariableIdentifier(name) {
			return ParsedWordTarget{}, false
		}
		if at := strings.IndexByte(prefix, '@'); at >= 0 {
			roomName := prefix[:at]
			obj := prefix[at+1:]
			if roomName == "" || obj == "" || strings.ContainsAny(roomName, "@#$^~") || strings.ContainsAny(obj, "@#$^~") {
				return ParsedWordTarget{}, false
			}
			return ParsedWordTarget{Kind: WordTargetRoomObject, Room: roomName, Obj: obj, WordName: strings.ToLower(name)}, true
		}
		if prefix == "" || strings.ContainsAny(prefix, "@#$^~") {
			return ParsedWordTarget{}, false
		}
		return ParsedWordTarget{Kind: WordTargetRoom, Room: prefix, WordName: strings.ToLower(name)}, true
	}
	if allowBare && isValidVariableIdentifier(s) {
		return ParsedWordTarget{Kind: WordTargetBare, WordName: strings.ToLower(s)}, true
	}
	return ParsedWordTarget{}, false
}

// WordBodyEntry represents a unique compiled ^ word body (1-indexed: BodyID 1..N).
type WordBodyEntry struct {
	BodyID      int
	Name        string
	NameID      int
	RoomName    string // "" for global / global object
	ObjName     string // "" for global / room
	IsGlobalObj bool
	Params      []WordParam
	Variadic    bool
	Body        []Node
}

// WordDispatchEntry maps a concrete callable target (1-indexed: DispatchID 1..K)
// to a WordBodyEntry plus the runtime context (RoomName, ObjName) it runs under.
type WordDispatchEntry struct {
	DispatchID int
	BodyID     int
	Name       string
	NameID     int
	ScopeKind  uint8  // 0=global, 1=room, 2=object (room-owned or global)
	RoomName   string // "" for global or global object
	ObjName    string // "" for global or room
	SwitchCtx  bool
}

// WordRegistry holds all compiled word bodies, dispatch entries, and name IDs
// shared across cgen, jsgen, glulx, and zcode.
type WordRegistry struct {
	Bodies          []WordBodyEntry     // 0-indexed slice; Bodies[i].BodyID == i+1
	Dispatches      []WordDispatchEntry // 0-indexed slice; Dispatches[i].DispatchID == i+1
	NameIDs         map[string]int      // lowercase word name -> 1..M
	GlobalDispatch  map[string]int      // lowercase word name -> DispatchID
	RoomDispatch    map[string]int      // "room\x00word" -> DispatchID
	ObjDispatch     map[string]int      // "room\x00obj\x00word" -> DispatchID (room="" for global obj)
	HasScoped       map[string]bool     // true if word name is defined on any room or object
	ObjCanonicalMap map[string]string   // lowercase obj alias -> canonical lowercase obj name
	ObjHomeRoom     map[string]string   // lowercase canonical obj name -> first room name (or "" if global)
}

// BuildWordRegistry collects all global, room, and object ^ words (flattening < parent
// inheritance into dispatch entries) for compiled backends.
func BuildWordRegistry(proj *GameProject) *WordRegistry {
	reg := &WordRegistry{
		NameIDs:         make(map[string]int),
		GlobalDispatch:  make(map[string]int),
		RoomDispatch:    make(map[string]int),
		ObjDispatch:     make(map[string]int),
		HasScoped:       make(map[string]bool),
		ObjCanonicalMap: make(map[string]string),
		ObjHomeRoom:     make(map[string]string),
	}
	for alias, canon := range proj.ObjectAliases {
		reg.ObjCanonicalMap[strings.ToLower(alias)] = strings.ToLower(canon)
	}

	internName := func(name string) int {
		low := strings.ToLower(name)
		if id, ok := reg.NameIDs[low]; ok {
			return id
		}
		id := len(reg.NameIDs) + 1
		reg.NameIDs[low] = id
		return id
	}

	addBody := func(name, roomName, objName string, isGlobalObj bool, params []WordParam, variadic bool, body []Node) int {
		low := strings.ToLower(name)
		nid := internName(low)
		bid := len(reg.Bodies) + 1
		reg.Bodies = append(reg.Bodies, WordBodyEntry{
			BodyID:      bid,
			Name:        low,
			NameID:      nid,
			RoomName:    roomName,
			ObjName:     objName,
			IsGlobalObj: isGlobalObj,
			Params:      params,
			Variadic:    variadic,
			Body:        body,
		})
		return bid
	}

	addDispatch := func(bodyID int, name string, scopeKind uint8, roomName, objName string, switchCtx bool) int {
		low := strings.ToLower(name)
		nid := internName(low)
		did := len(reg.Dispatches) + 1
		reg.Dispatches = append(reg.Dispatches, WordDispatchEntry{
			DispatchID: did,
			BodyID:     bodyID,
			Name:       low,
			NameID:     nid,
			ScopeKind:  scopeKind,
			RoomName:   roomName,
			ObjName:    objName,
			SwitchCtx:  switchCtx,
		})
		return did
	}

	// 1. Global words
	for _, wn := range proj.CustomWordOrder {
		body := proj.CustomWords[wn]
		params := proj.CustomWordParams[wn]
		variadic := proj.CustomWordVariadic[wn]
		bid := addBody(wn, "", "", false, params, variadic, body)
		did := addDispatch(bid, wn, 0, "", "", false)
		reg.GlobalDispatch[strings.ToLower(wn)] = did
	}

	// 2. Global object words (bodies first, keyed by global obj lowercase name -> word -> bodyID)
	globalObjBodies := make(map[string]map[string]int)
	for _, objKey := range proj.GlobalObjOrder {
		obj := proj.GlobalObjects[objKey]
		lowObj := strings.ToLower(obj.Name)
		if _, exists := reg.ObjHomeRoom[lowObj]; !exists {
			reg.ObjHomeRoom[lowObj] = ""
		}
		m := make(map[string]int)
		for _, wn := range obj.WordOrder {
			lowW := strings.ToLower(wn)
			bid := addBody(lowW, "", lowObj, true, obj.WordParams[wn], obj.WordVariadic[wn], obj.Words[wn])
			m[lowW] = bid
			reg.HasScoped[lowW] = true
		}
		globalObjBodies[lowObj] = m
	}

	// Resolve inherited words for a global or room object.
	resolveObjInherited := func(obj *ObjectDef, ownBodies map[string]int) map[string]int {
		merged := make(map[string]int)
		// Walk parent chain (collect ancestors, apply furthest-first)
		var chain []*ObjectDef
		visited := make(map[string]bool)
		curr := strings.ToLower(strings.TrimPrefix(obj.Parent, "@"))
		for depth := 0; curr != "" && depth < 32; depth++ {
			if visited[curr] {
				break
			}
			visited[curr] = true
			if canon, ok := reg.ObjCanonicalMap[curr]; ok {
				curr = canon
			}
			pObj, ok := proj.GlobalObjects[curr]
			if !ok {
				break
			}
			chain = append(chain, pObj)
			curr = strings.ToLower(strings.TrimPrefix(pObj.Parent, "@"))
		}
		for i := len(chain) - 1; i >= 0; i-- {
			pKey := strings.ToLower(chain[i].Name)
			for _, wn := range chain[i].WordOrder {
				lowW := strings.ToLower(wn)
				if bid, ok := globalObjBodies[pKey][lowW]; ok {
					merged[lowW] = bid
				}
			}
		}
		for lowW, bid := range ownBodies {
			merged[lowW] = bid
		}
		return merged
	}

	// Register dispatch entries for global objects (including inherited)
	for _, objKey := range proj.GlobalObjOrder {
		obj := proj.GlobalObjects[objKey]
		lowObj := strings.ToLower(obj.Name)
		merged := resolveObjInherited(obj, globalObjBodies[lowObj])
		// Deterministic order: own + parent names sorted
		names := sortedKeys(merged)
		for _, lowW := range names {
			did := addDispatch(merged[lowW], lowW, 2, "", lowObj, true)
			reg.ObjDispatch["\x00"+lowObj+"\x00"+lowW] = did
			reg.HasScoped[lowW] = true
		}
	}

	// 3. Room words & room-owned object words
	for _, rName := range proj.RoomOrder {
		r := proj.Rooms[rName]
		lowRoom := strings.ToLower(rName)
		for _, wn := range r.WordOrder {
			lowW := strings.ToLower(wn)
			if lowW == "_enter" || lowW == "_exit" {
				continue
			}
			bid := addBody(lowW, lowRoom, "", false, r.WordParams[wn], r.WordVariadic[wn], r.Words[wn])
			did := addDispatch(bid, lowW, 1, lowRoom, "", true)
			reg.RoomDispatch[lowRoom+"\x00"+lowW] = did
			reg.HasScoped[lowW] = true
		}
		for i := range r.Objects {
			obj := &r.Objects[i]
			lowObj := strings.ToLower(obj.Name)
			if hr, exists := reg.ObjHomeRoom[lowObj]; !exists || hr == "" {
				reg.ObjHomeRoom[lowObj] = lowRoom
			}
			ownBodies := make(map[string]int)
			for _, wn := range obj.WordOrder {
				lowW := strings.ToLower(wn)
				bid := addBody(lowW, lowRoom, lowObj, false, obj.WordParams[wn], obj.WordVariadic[wn], obj.Words[wn])
				ownBodies[lowW] = bid
				reg.HasScoped[lowW] = true
			}
			merged := resolveObjInherited(obj, ownBodies)
			for _, lowW := range sortedKeys(merged) {
				did := addDispatch(merged[lowW], lowW, 2, lowRoom, lowObj, true)
				reg.ObjDispatch[lowRoom+"\x00"+lowObj+"\x00"+lowW] = did
				reg.HasScoped[lowW] = true
			}
		}
	}

	return reg
}

func (reg *WordRegistry) canonObj(name string) string {
	low := strings.ToLower(strings.TrimPrefix(name, "@"))
	if canon, ok := reg.ObjCanonicalMap[low]; ok {
		return canon
	}
	return low
}

// InternName ensures a word name has a NameID (even if only referenced in ~name).
func (reg *WordRegistry) InternName(name string) int {
	low := strings.ToLower(name)
	if id, ok := reg.NameIDs[low]; ok {
		return id
	}
	id := len(reg.NameIDs) + 1
	reg.NameIDs[low] = id
	return id
}

// ResolveTarget resolves a ParsedWordTarget statically from compile-time scope (curRoom, curObj).
// Returns dispatchID (0 if not found).
func (reg *WordRegistry) ResolveTarget(curRoom, curObj string, pt ParsedWordTarget) int {
	lowRoom := strings.ToLower(curRoom)
	lowObj := reg.canonObj(curObj)
	switch pt.Kind {
	case WordTargetBare:
		if lowObj != "" {
			if lowRoom != "" {
				if did, ok := reg.ObjDispatch[lowRoom+"\x00"+lowObj+"\x00"+pt.WordName]; ok {
					return did
				}
			}
			if did, ok := reg.ObjDispatch["\x00"+lowObj+"\x00"+pt.WordName]; ok {
				return did
			}
		}
		if lowRoom != "" {
			if did, ok := reg.RoomDispatch[lowRoom+"\x00"+pt.WordName]; ok {
				return did
			}
		}
		return reg.GlobalDispatch[pt.WordName]
	case WordTargetGlobal:
		return reg.GlobalDispatch[pt.WordName]
	case WordTargetRoom:
		return reg.RoomDispatch[strings.ToLower(pt.Room)+"\x00"+pt.WordName]
	case WordTargetGlobalObject:
		return reg.ObjDispatch["\x00"+reg.canonObj(pt.Obj)+"\x00"+pt.WordName]
	case WordTargetRoomObject:
		return reg.ObjDispatch[strings.ToLower(pt.Room)+"\x00"+reg.canonObj(pt.Obj)+"\x00"+pt.WordName]
	case WordTargetObject:
		co := reg.canonObj(pt.Obj)
		if lowRoom != "" {
			if did, ok := reg.ObjDispatch[lowRoom+"\x00"+co+"\x00"+pt.WordName]; ok {
				return did
			}
		}
		if hr, ok := reg.ObjHomeRoom[co]; ok {
			if did, ok2 := reg.ObjDispatch[hr+"\x00"+co+"\x00"+pt.WordName]; ok2 {
				return did
			}
		}
		return reg.ObjDispatch["\x00"+co+"\x00"+pt.WordName]
	}
	return 0
}

// ResolveRefValue computes the signed integer WordRef value for a ~... token at compile time:
// > 0: concrete DispatchID
// < 0: -NameID (unresolved in caller scope, still carries word name for word_of)
// 0: invalid
func (reg *WordRegistry) ResolveRefValue(curRoom, curObj, token string) int {
	pt, ok := ParseWordRefTarget(token)
	if !ok {
		return 0
	}
	if did := reg.ResolveTarget(curRoom, curObj, pt); did > 0 {
		return did
	}
	if nid, ok := reg.NameIDs[pt.WordName]; ok {
		return -nid
	}
	return 0
}

func validateWordName(name, scopeDesc string, seen map[string]bool) error {
	low := strings.ToLower(name)
	if BuiltinWords[low] {
		return fmt.Errorf("cannot define custom word '^ %s' in %s: conflicts with built-in word", name, scopeDesc)
	}
	if seen[low] {
		return fmt.Errorf("duplicate word definition '^ %s' in %s", name, scopeDesc)
	}
	seen[low] = true
	return nil
}

func sortedKeys(m map[string]int) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	for i := 1; i < len(keys); i++ {
		for j := i; j > 0 && keys[j] < keys[j-1]; j-- {
			keys[j], keys[j-1] = keys[j-1], keys[j]
		}
	}
	return keys
}
