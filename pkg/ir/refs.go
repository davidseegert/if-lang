package ir

import "strings"

// maxRefPatternVariants bounds the cartesian product when a command pattern
// contains several object references. Alias lists are normally tiny; the cap
// is only a safety net against pathological input.
const maxRefPatternVariants = 256

// expandCommandRefs rewrites @name and #room@name tokens in command patterns
// into the referenced object's stacked-@ header names. The first matching
// object wins (current room, then global objects, then rooms in load order),
// so authors can use #room@name when they need to be explicit. Object
// references are only a parsing convenience: after expansion the command is
// an ordinary literal-word pattern and every backend matches it unchanged.
func expandCommandRefs(proj *GameProject) {
	roomByName := make(map[string]*RoomDef, len(proj.Rooms))
	for name, r := range proj.Rooms {
		roomByName[strings.ToLower(NormalizeNFC(name))] = r
	}

	expand := func(cmd *CommandDef, ctx *RoomDef) {
		if cmd == nil || len(cmd.Aliases) == 0 {
			return
		}
		var out [][]string
		seen := make(map[string]bool)
		for _, pat := range cmd.Aliases {
			for _, variant := range expandCommandPattern(proj, roomByName, pat, ctx) {
				key := strings.Join(variant, "\x00")
				if seen[key] {
					continue
				}
				seen[key] = true
				out = append(out, variant)
			}
		}
		if len(out) > 0 {
			cmd.Aliases = out
			cmd.Names = out[0]
		}
	}

	for i := range proj.GlobalCommands {
		expand(&proj.GlobalCommands[i], nil)
	}
	for _, rn := range proj.RoomOrder {
		r := proj.Rooms[rn]
		if r == nil {
			continue
		}
		for i := range r.Commands {
			expand(&r.Commands[i], r)
		}
		for oi := range r.Objects {
			o := &r.Objects[oi]
			for i := range o.Commands {
				expand(&o.Commands[i], r)
			}
		}
	}
	for _, key := range proj.GlobalObjOrder {
		o := proj.GlobalObjects[key]
		if o == nil {
			continue
		}
		for i := range o.Commands {
			expand(&o.Commands[i], nil)
		}
	}
}

func expandCommandPattern(proj *GameProject, roomByName map[string]*RoomDef, pattern []string, ctx *RoomDef) [][]string {
	variants := [][]string{{}}
	for _, tok := range pattern {
		if !isObjectRefToken(tok) {
			for i := range variants {
				variants[i] = append(variants[i], tok)
			}
			continue
		}
		alts, ok := resolveObjectRef(proj, roomByName, tok, ctx)
		if !ok || len(alts) == 0 {
			for i := range variants {
				variants[i] = append(variants[i], tok)
			}
			continue
		}
		next := make([][]string, 0, len(variants)*len(alts))
		for _, v := range variants {
			for _, alt := range alts {
				nv := make([]string, 0, len(v)+len(alt))
				nv = append(nv, v...)
				nv = append(nv, alt...)
				next = append(next, nv)
				if len(next) >= maxRefPatternVariants {
					break
				}
			}
			if len(next) >= maxRefPatternVariants {
				break
			}
		}
		variants = next
	}
	return variants
}

func isObjectRefToken(tok string) bool {
	if strings.HasPrefix(tok, "@") && len(tok) > 1 {
		return true
	}
	return strings.HasPrefix(tok, "#") && strings.Contains(tok, "@")
}

// resolveObjectRef returns the mandatory name sets of the object referenced by
// tok. The first match wins; no ambiguity resolution is attempted.
func resolveObjectRef(proj *GameProject, roomByName map[string]*RoomDef, tok string, ctx *RoomDef) ([][]string, bool) {
	if strings.HasPrefix(tok, "#") {
		at := strings.Index(tok, "@")
		if at <= 1 || at == len(tok)-1 {
			return nil, false
		}
		roomName := strings.TrimPrefix(tok[:at], "#")
		name := tok[at+1:]
		r := roomByName[strings.ToLower(NormalizeNFC(roomName))]
		if r == nil {
			return nil, false
		}
		if o := findObjectInDefs(r.Objects, name); o != nil {
			return objectRefNames(o), true
		}
		return nil, false
	}

	name := strings.TrimPrefix(tok, "@")
	if strings.HasPrefix(name, "@") { // @@obj: global objects only
		name = strings.TrimPrefix(name, "@")
		if name == "" {
			return nil, false
		}
		for _, key := range proj.GlobalObjOrder {
			if o := proj.GlobalObjects[key]; o != nil && objectMatchesRefDef(o, name) {
				return objectRefNames(o), true
			}
		}
		return nil, false
	}
	if name == "" {
		return nil, false
	}

	// Same room first, then global objects, then other rooms in load order.
	if ctx != nil {
		if o := findObjectInDefs(ctx.Objects, name); o != nil {
			return objectRefNames(o), true
		}
	}
	for _, key := range proj.GlobalObjOrder {
		if o := proj.GlobalObjects[key]; o != nil && objectMatchesRefDef(o, name) {
			return objectRefNames(o), true
		}
	}
	for _, rn := range proj.RoomOrder {
		r := proj.Rooms[rn]
		if r == nil || r == ctx {
			continue
		}
		if o := findObjectInDefs(r.Objects, name); o != nil {
			return objectRefNames(o), true
		}
	}
	return nil, false
}

func findObjectInDefs(objs []ObjectDef, name string) *ObjectDef {
	for i := range objs {
		if objectMatchesRefDef(&objs[i], name) {
			return &objs[i]
		}
	}
	return nil
}

func objectMatchesRefDef(o *ObjectDef, name string) bool {
	if o == nil {
		return false
	}
	name = NormalizeNFC(name)
	if strings.EqualFold(NormalizeNFC(o.Name), name) {
		return true
	}
	for _, ap := range o.AltPrimaries {
		if ap != "" && strings.EqualFold(NormalizeNFC(ap), name) {
			return true
		}
	}
	for _, alt := range o.Alts {
		if len(alt) == 1 && strings.EqualFold(NormalizeNFC(alt[0]), name) {
			return true
		}
		if len(alt) > 1 && strings.EqualFold(NormalizeNFC(strings.Join(alt, "_")), name) {
			return true
		}
	}
	return false
}

// objectRefNames returns the mandatory name words of every stacked @ header.
func objectRefNames(o *ObjectDef) [][]string {
	var alts [][]string
	add := func(words []string) {
		if len(words) == 0 {
			return
		}
		clean := make([]string, len(words))
		for i, w := range words {
			clean[i] = strings.ToLower(NormalizeNFC(w))
		}
		alts = append(alts, clean)
	}
	for _, alt := range o.Alts {
		add(alt)
	}
	if len(alts) == 0 {
		add(o.Names)
	}
	if len(alts) == 0 && o.Name != "" {
		alts = append(alts, []string{strings.ToLower(NormalizeNFC(o.Name))})
	}
	return alts
}
