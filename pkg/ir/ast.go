package ir

import (
	"seegert.org/interactive-fiction/pkg/diag"
	"seegert.org/interactive-fiction/pkg/tagreg"
)

// Node is an AST node inside a .if script block.
type Node interface {
	isNode()
}

type TextPartKind uint8

const (
	TextLit TextPartKind = iota
	TextVar
	TextNewline
	TextStylePart
)

type TextPart struct {
	Kind  TextPartKind
	Value string // literal string (for TextLit/TextStylePart raw tag) or var token like "$x" or "&y" (for TextVar)
	Count int    // newline count for TextNewline
	Style tagreg.StyleTag
}

type TextNode struct {
	Parts           []TextPart
	SuppressNewline bool
	Span            diag.Span
}

func (TextNode) isNode() {}

type ScriptNode struct {
	ClearStack bool // true for ':', false for ';'
	Tokens     []string
	Span       diag.Span
}

func (ScriptNode) isNode() {}

type IfBranch struct {
	CondTokens []string // nil for bare '~' (else)
	Body       []Node
	Span       diag.Span
}

type IfChainNode struct {
	Branches []IfBranch
}

func (IfChainNode) isNode() {}

type WhileNode struct {
	CondTokens []string
	Body       []Node
	Span       diag.Span
}

func (WhileNode) isNode() {}

type IterLoopNode struct {
	VarName    string
	ExprTokens []string
	Body       []Node
	Span       diag.Span
}

func (IterLoopNode) isNode() {}

type ChoiceOption struct {
	Header      string
	Key         string
	FullText    string
	Description string
	CondTokens  []string
	Body        []Node
}

type ChoiceNode struct {
	Prompt  string
	Options []ChoiceOption
	Span    diag.Span
}

func (ChoiceNode) isNode() {}

type InputNode struct {
	Spec      PlaceholderSpec
	Prompt    *TextNode
	RawPrompt string
	Span      diag.Span
}

func (InputNode) isNode() {}

type VarDefNode struct {
	Name  string
	Value string
	Span  diag.Span
}

func (VarDefNode) isNode() {}

type TempVarDefNode struct {
	Name  string
	Value string
	Span  diag.Span
}

func (TempVarDefNode) isNode() {}

// GuardBranch represents an enclosing conditional guard around an object or command.
type GuardBranch struct {
	PriorFalse [][]string // earlier branches in the if/else chain that must be false
	Cond       []string   // if non-nil, must evaluate to true
}

// CommandDef represents a '!' command block (possibly with multiple header lines sharing one body).
type CommandDef struct {
	Names   []string
	Aliases [][]string // multiple '!' headers sharing the same body
	Guards  []GuardBranch
	Body    []Node
	Source  string // file/section identifier for diagnostics
}

// ObjectDef represents an '@' object definition inside a room or global objects file.
type ObjectDef struct {
	Name          string // primary identifier (no leading @)
	Names         []string
	OptionalNames []string
	Alts          [][]string // stacked @ headers: mandatory names per alternative (canonical included)
	AltOptionals  [][]string // optional names per alternative, parallel to Alts
	AltPrimaries  []string   // primary identifier per alternative, parallel to Alts
	CanonAlt      int        // index of canonical alternative in Alts (always 0: the first stacked header)
	Parent        string
	Guards        []GuardBranch
	Body          []Node // top-level description body (when object name typed alone)
	Variables     map[string]string
	TempVariables map[string]string
	Commands      []CommandDef
	Words         map[string][]Node      // lowercase word name -> body
	WordParams    map[string][]WordParam // lowercase word name -> declared input params
	WordVariadic  map[string]bool        // lowercase word name -> trailing '...' variadic flag
	WordOrder     []string
	IsGlobal      bool
	RoomName      string // empty for global objects in objects/*.if
}

// RoomDef represents a parsed .if room file.
type RoomDef struct {
	Name          string // relative room name without '#' or '.if'
	Body          []Node
	OnEnter       []Node
	OnExit        []Node
	Variables     map[string]string
	TempVariables map[string]string
	Commands      []CommandDef
	Words         map[string][]Node      // lowercase word name -> body (excluding _enter/_exit)
	WordParams    map[string][]WordParam // lowercase word name -> declared input params
	WordVariadic  map[string]bool        // lowercase word name -> trailing '...' variadic flag
	WordOrder     []string
	Objects       []ObjectDef
}

// PhraseAlias maps a contiguous sequence of surface words to canonical word(s).
type PhraseAlias struct {
	Pattern   []string
	Canonical []string
}

// SplitAlias maps a non-adjacent "first ... last" pair (e.g. German separable verb)
// to canonical word(s).
type SplitAlias struct {
	First     string
	Last      string
	Canonical []string
}

// GameProject holds all parsed resources of an Interactive Fiction project.
type GameProject struct {
	GameDir            string
	Config             map[string]string
	GlobalVars         map[string]string
	Aliases            map[string]string // normalized lowercase word -> canonical lowercase word
	AliasGroups        [][]string        // each group: [canonical, alias1, alias2, ...]
	PhraseAliases      []PhraseAlias     // sorted by descending len(Pattern)
	SplitAliases       []SplitAlias
	HasIgnore          bool
	IgnoreWords        []string
	IgnoreSet          map[string]bool
	Rooms              map[string]*RoomDef
	RoomOrder          []string
	GlobalObjects      map[string]*ObjectDef // lowercase primary name -> ObjectDef
	GlobalObjOrder     []string
	ObjectAliases      map[string]string      // lowercase alias primary -> lowercase canonical primary (stacked @ headers)
	GlobalCommands     []CommandDef           // ordered: commands.if first, then commands/*.if by specificity
	MessageHandlers    map[string][]Node      // _message_* config key -> parsed body
	ObjectCommandWords []string               // canonical first words of all non-_ commands defined on objects
	CustomWords        map[string][]Node      // lowercase global word name -> body
	CustomWordParams   map[string][]WordParam // lowercase global word name -> declared input params
	CustomWordVariadic map[string]bool        // lowercase global word name -> trailing '...' variadic flag
	CustomWordOrder    []string
	Callbacks          map[string][]Node // snake_case callback name -> body
	Language           string
}
