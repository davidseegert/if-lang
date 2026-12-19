package ir

import (
	"fmt"
	"sort"
	"strings"
)

// DumpProject produces a deterministic, human-readable text snapshot of a parsed GameProject
// suitable for golden IR tests.
func DumpProject(proj *GameProject) string {
	var b strings.Builder

	fmt.Fprintf(&b, "LANG %s\n", proj.Language)

	if len(proj.GlobalVars) > 0 {
		keys := sortedStringKeys(proj.GlobalVars)
		for _, k := range keys {
			fmt.Fprintf(&b, "GLOBAL_VAR $%s = %s\n", k, proj.GlobalVars[k])
		}
	}

	for _, gname := range proj.GlobalObjOrder {
		dumpObject(&b, proj.GlobalObjects[gname], "GLOBAL_")
	}

	for _, rname := range proj.RoomOrder {
		r := proj.Rooms[rname]
		fmt.Fprintf(&b, "ROOM #%s\n", r.Name)
		if len(r.Variables) > 0 {
			for _, k := range sortedStringKeys(r.Variables) {
				fmt.Fprintf(&b, "  VAR $%s = %s\n", k, r.Variables[k])
			}
		}
		if len(r.OnEnter) > 0 {
			b.WriteString("  ON_ENTER\n")
			dumpNodes(&b, r.OnEnter, "    ")
		}
		if len(r.OnExit) > 0 {
			b.WriteString("  ON_EXIT\n")
			dumpNodes(&b, r.OnExit, "    ")
		}
		if len(r.Body) > 0 {
			b.WriteString("  BODY\n")
			dumpNodes(&b, r.Body, "    ")
		}
		for _, wn := range r.WordOrder {
			fmt.Fprintf(&b, "  WORD ^%s\n", wn)
			dumpNodes(&b, r.Words[wn], "    ")
		}
		for _, cmd := range r.Commands {
			dumpCommand(&b, cmd, "  ")
		}
		for i := range r.Objects {
			dumpObject(&b, &r.Objects[i], "  ")
		}
	}

	for _, cmd := range proj.GlobalCommands {
		dumpCommand(&b, cmd, "GLOBAL_")
	}
	for _, wn := range proj.CustomWordOrder {
		fmt.Fprintf(&b, "GLOBAL_WORD ^%s\n", wn)
		dumpNodes(&b, proj.CustomWords[wn], "  ")
	}
	if len(proj.Callbacks) > 0 {
		keys := make([]string, 0, len(proj.Callbacks))
		for k := range proj.Callbacks {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			fmt.Fprintf(&b, "CALLBACK ^%s\n", k)
			dumpNodes(&b, proj.Callbacks[k], "  ")
		}
	}
	return b.String()
}

func dumpObject(b *strings.Builder, obj *ObjectDef, indent string) {
	parent := ""
	if obj.Parent != "" {
		parent = " < " + obj.Parent
	}
	var alts []string
	for _, a := range obj.Alts {
		alts = append(alts, strings.Join(a, " "))
	}
	fmt.Fprintf(b, "%sOBJ @%s%s alts=[%s]\n", indent, obj.Name, parent, strings.Join(alts, " | "))
	if len(obj.Variables) > 0 {
		for _, k := range sortedStringKeys(obj.Variables) {
			fmt.Fprintf(b, "%s  VAR $%s = %s\n", indent, k, obj.Variables[k])
		}
	}
	if len(obj.Body) > 0 {
		b.WriteString(indent + "  BODY\n")
		dumpNodes(b, obj.Body, indent+"    ")
	}
	for _, wn := range obj.WordOrder {
		fmt.Fprintf(b, "%s  WORD ^%s\n", indent, wn)
		dumpNodes(b, obj.Words[wn], indent+"    ")
	}
	for _, cmd := range obj.Commands {
		dumpCommand(b, cmd, indent+"  ")
	}
}

func dumpCommand(b *strings.Builder, cmd CommandDef, indent string) {
	var alts []string
	for _, a := range cmd.Aliases {
		alts = append(alts, strings.Join(a, " "))
	}
	fmt.Fprintf(b, "%sCMD !%s aliases=[%s]\n", indent, strings.Join(cmd.Names, " "), strings.Join(alts, " | "))
	dumpNodes(b, cmd.Body, indent+"  ")
}

func dumpNodes(b *strings.Builder, nodes []Node, indent string) {
	for _, n := range nodes {
		switch x := n.(type) {
		case TextNode:
			var parts []string
			for _, p := range x.Parts {
				switch p.Kind {
				case TextLit:
					parts = append(parts, fmt.Sprintf("lit(%q)", p.Value))
				case TextVar:
					parts = append(parts, fmt.Sprintf("var(%s)", p.Value))
				case TextNewline:
					parts = append(parts, fmt.Sprintf("nl(%d)", p.Count))
				case TextStylePart:
					parts = append(parts, "style("+p.Value+")")
				}
			}
			fmt.Fprintf(b, "%sTEXT@L%d [%s]\n", indent, x.Span.Line, strings.Join(parts, " "))
		case ScriptNode:
			sig := ":"
			if !x.ClearStack {
				sig = ";"
			}
			fmt.Fprintf(b, "%sSCRIPT@L%d %s %s\n", indent, x.Span.Line, sig, strings.Join(x.Tokens, " "))
		case IfChainNode:
			for i, br := range x.Branches {
				if i == 0 {
					fmt.Fprintf(b, "%sIF@L%d %s\n", indent, br.Span.Line, strings.Join(br.CondTokens, " "))
				} else if br.CondTokens != nil {
					fmt.Fprintf(b, "%sELIF@L%d %s\n", indent, br.Span.Line, strings.Join(br.CondTokens, " "))
				} else {
					fmt.Fprintf(b, "%sELSE@L%d\n", indent, br.Span.Line)
				}
				dumpNodes(b, br.Body, indent+"  ")
			}
		case WhileNode:
			fmt.Fprintf(b, "%sWHILE@L%d %s\n", indent, x.Span.Line, strings.Join(x.CondTokens, " "))
			dumpNodes(b, x.Body, indent+"  ")
		case IterLoopNode:
			fmt.Fprintf(b, "%sITER@L%d %%%s %s\n", indent, x.Span.Line, x.VarName, strings.Join(x.ExprTokens, " "))
			dumpNodes(b, x.Body, indent+"  ")
		case ChoiceNode:
			fmt.Fprintf(b, "%sCHOICE@L%d %q\n", indent, x.Span.Line, x.Prompt)
			for _, opt := range x.Options {
				fmt.Fprintf(b, "%s  OPT %q cond=[%s]\n", indent, opt.Header, strings.Join(opt.CondTokens, " "))
				dumpNodes(b, opt.Body, indent+"    ")
			}
		case InputNode:
			fmt.Fprintf(b, "%sINPUT@L%d <%s%s> prompt=%q\n", indent, x.Span.Line, x.Spec.Type, x.Spec.VarName, x.RawPrompt)
		case VarDefNode:
			fmt.Fprintf(b, "%sVARDEF@L%d $%s = %s\n", indent, x.Span.Line, x.Name, x.Value)
		case TempVarDefNode:
			fmt.Fprintf(b, "%sTEMPDEF@L%d &%s = %s\n", indent, x.Span.Line, x.Name, x.Value)
		}
	}
}

func sortedStringKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
