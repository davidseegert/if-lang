# Interactive Fiction Engine Manual

## 1. File Structure
All game assets are stored within the `data/` folder (or a custom game directory passed via `-game`):
* **`rooms/`**: Room `.if` files defining locations, room descriptions, and local commands.
* **`objects/`**: Global object definitions and templates (e.g. `data/objects/lamp.if`). An optional `@ _object` template in `objects/_object.if` or `objects.if` provides an implicit fallback for every object.
* **`commands.if`** & **`commands/`**: Globally available interaction commands.
* **`aliases.if`** & **`aliases/`**: Global synonyms and aliases.
* **`config.if`** & **`config/`**: System configuration and default output variables.
* **`variables.if`**: Default global variable declarations.
* **`words/`**: Custom user-defined Forth words and `_`-prefixed lifecycle callbacks (`.if` files).
* **`server/`**: Custom web assets (`index.html`, `style.css`, media files) served at the web root.

---

## 2. Syntax Quick Reference

| Char | Meaning |
| :--- | :--- |
| `..` | Suppress newline and join with a space (end of line), join lines (start of line), remove space / glue words (mid-line, e.g. before punctuation), or blank line (alone) |
| `@`  | Object definition or reference (e.g. `@ key`, `: player_take @key`, `! take @key`) |
| `!`  | Command definition (e.g. `! north` or `! buy <number$amount> <word$item>`) |
| `:`  | Script command line (clears the Forth stack prior to execution) |
| `;`  | Script command line (preserves caller stack; used in custom words) |
| `?`  | Conditional "if" block (condition evaluated on a fresh stack; executes indented lines if true) |
| `~`  | Conditional "else" (bare `~`) or "elseif" (`~ <condition>`, evaluated on a fresh stack) |
| `%`  | While loop (condition evaluated on a fresh stack each check; repeats indented block while true) |
| `%var` | Iterator loop (values evaluated on a fresh stack, e.g. `%i 1..3` or `%fruit apple banana`) |
| `>`  | Multiple-choice input prompt |
| `$`  | Persistent variable (`$var` — bubbles up local object (+ `< parent` chain, ending at implicit `_object` when defined) → room → global object (+ parents) → global; copy-on-write on inherited `set` writes) |
| `$$` | Explicit global variable reference (bypasses local room/object shadowing) |
| `&`  | Temporary in-memory variable (cleared each turn) |
| `#`  | Room reference (e.g. `#kitchen`) |
| `'`  | Comment line (ignored by engine) |
| `\|` | Preformatted line: everything after the `\|` prints verbatim (leading spaces preserved; `$vars` still interpolate; `..` glue not applied) |
| `\n` | Explicit newline inside text lines |

---

Command matching is bag-of-words (any order, extra filler ignored), and every input word is spent **only once** across the whole match: words that matched the object are consumed before its command pattern is tried, so `ask polly about banana` cannot fire a `! ask polly` handler — the word must be typed twice (`ask polly about polly`). The same pooling applies inside a pattern (`! double double` needs `double double`). Identical in the Go engine and all compiled runtimes (conformance case `14_parrot_word_once`).

Stacked `@` lines directly above an object body are alternative names (nicknames) for **one** object — the body, commands, and variables belong to all of them, and each line keeps its own mandatory/optional words (`@ regenschirm < takeable` / `@ brolly, black`). The **first line is always the canonical name** (put `< parent` there, mirroring stacked `!` commands whose first line is primary); blank lines and comments between stacked lines do not split the group. All state (`$_location`, `$_amount`, inventory display, `$_object`) is stored under the canonical name, and scripts may reference any name interchangeably (`player_take @brolly`, `: set @umbrella$polished 1`). Works identically in the Go engine and all compiled runtimes (conformance case `20_object_aliases`). `aliases.if` instead equates *words* everywhere in the game.

Every object also implicitly falls back to a global `@ _object` template **after** its explicit `< parent` chain. Define `@ _object` in `data/objects/_object.if` or `data/objects.if` for shared default commands/guards/variables/temp variables/`^` words/`_name` values; if `_object` is undefined the fallback is silently ignored and behavior is unchanged. `_object` itself never self-inherits, and explicit parents still take precedence (`child < furniture` checks `child` → `furniture` → `_object`). `_object` is a normal global template (copy-on-write variables, `@@_object$var`, explicit `@ thing < _object` all work). Works identically in the Go engine and all compiled runtimes (conformance case `37_object_implicit_parent`).

A `!` pattern may declare optional literal words after a comma, mirroring object optional adjectives: `! hang <object$item>, up` accepts `hang cloak`, `hang cloak up`, and `hang up cloak`. Each optional word is independently optional, expands to pattern variants sharing the same body, and works with stacked `!` headers, placeholders, and `@obj` references. A matched optional word counts toward specificity; under strict `ignore.if` matching it is consumed when present. Up to 8 optional words per header. Identical in the Go engine and all compiled runtimes (conformance case `40_optional_command_words`).

In command headers, `<text>` and `_` are anonymous remainder placeholders: they consume all remaining unused input words (at least one) like `<text$var>` but bind no variable. `_` is shorthand for `<text>`; the other anonymous placeholders are `<object>`, `<word>`, `<number>`, and `<float>`. In alias files, `first _ last` declares a separable/split alias. Elsewhere `...` in a `^` word header marks variadic stack input.

A `!` pattern may name an object directly with `@name` or `#room@name`. The token expands to every stacked `@` name of that object, so one command covers all its aliases:

```
! take @regenschirm
    : player_take @regenschirm
```

matches `take regenschirm` and `take brolly`. A bare `@name` uses the first definition found — current room, then `objects/`, then other rooms — while `#room@name` looks only in that room. This is name expansion, not an object binding: the referenced object does not have to be present, and optional words (`@ brolly, black`) stay ordinary optional names. Use `<object$var>` when the command should accept whichever accessible object the player names. Use references from room/global commands (or to a *different* object); a command already inside `@ name` applies to all of that object's names without one — the object's own name is already spent identifying it. Works identically in the Go engine and all compiled runtimes (conformance case `21_object_ref_commands`).

## 3. Text & Story Formatting
* Plain text lines are printed directly to the screen with an automatic trailing newline.
* Trailing `..` on a line suppresses the newline, continuing on the next line with a single space.
* Starting a line with `..` merges it seamlessly with the preceding line.
* Mid-line `..` (between words on the same line) **removes** the space around it, gluing the words together — e.g. `You have $gold .. coins!` puts no space before the punctuation following the value; `Day $days .. now.` prints `Day 1now.`.
* `..` alone on a line outputs an empty blank line.
* `\n` tokens inside text output explicit extra line breaks.
* A line whose first non-whitespace character is `|` is **preformatted**: everything after the `|` is printed verbatim — leading spaces are content (not structure), `..` glue and `\n` escapes are not processed, and the content is never parsed as a directive, command, or object. `$variables` still interpolate per token. A bare `|` line prints an empty line. Use for ASCII maps, tables, and aligned columns. Works identically in the Go engine and all compiled runtimes (conformance case `17_raw_text_blocks`). Use paired `<# fixed #>` / `<# /fixed #>` presentation tags when you also want fixed-pitch styling.

### Tags (`<# ... #>`)

Tags are engine output events embedded in story text or placed standalone; each target has a registry of tags it renders, maps, or drops. Presentation tags (colours/styles) are cross-target; engine tags such as choices are emitted by the engine; web/media and custom tags are handled by the web frontend only. Standalone style-only lines emit no visible newline. Style state persists across lines/turns until closed or reset; closing tags pop the previous value of that channel.

* **Foreground colours:** `black`, `red`, `green`, `yellow`, `blue`, `magenta`, `cyan`, `white`, `lightgray`, `mediumgray`, `darkgray`, `color_default` (host default).
* **Background colours:** the same palette prefixed with `bg_` (`bg_red`, `bg_lightgray`, `bg_default`, …).
* **Text styles:** `bold`, `italic`, `reverse`, `fixed` (no underline).
* **Closing:** `<# /red #>`, `<# /bg_red #>`, `<# /color_default #>`, `<# /bg_default #>`, `<# /bold #>`, etc.
* **Reset:** `<# style_reset #>` (unpaired) restores all styles/colours to host defaults and clears open scopes.
* **Global switch:** `$ _tags true|false` in `config.if`; `--tags=true|false` on CLI/compiler commands.
* **Variables inside tags:** `$var` / `&temp` references inside a `<# ... #>` marker are interpolated in place, both inline and on standalone tag lines (quoted string values are unquoted). Keep machine-readable payloads inside the tag (`<# state $cash $day $city #>`) so text-only targets strip them along with the tag.
* **Rendering:** web → styled spans; ANSI-capable terminals (C89 / Go CLI) → SGR on TTY unless `NO_COLOR` is set; Z-Machine → `set_colour` / `set_text_style`; Glulx → Glk style hints (best-effort). With tags disabled, all `<# ... #>` commands and media annotations are stripped. Host/media tags (`show_canvas`, `image`, `play_music`, `play_sound`, custom tags) are rendered only by the browser shell.

---

## 4. Scripting & Forth Stack Words
Script lines (`:` and `;`) execute tokens from **right to left** using a stack-based model.

All condition and loop directives (`?`, `~ <condition>`, `%`, `%var`) clear the stack **before** evaluating their condition/value expression, then pop the resulting boolean (or iterator values). Use `&`/`$` variables—not leftover stack values—to carry state between lines. `;` is the only line type that preserves values across lines (used for multi-line stack scripting inside `^` words).

### Own-Stack Expression Blocks `( ... )`
Wrap part of a script expression in `( ... )` to evaluate it on its own fresh stack and then splice its leftover results onto the parent stack. This groups sub-expressions without exposing intermediate values to surrounding words:

```if
: print + (+ 1 1) (+ 7 4)          ' prints 13
: print + (dup 5)                 ' prints 10 (block leaves two 5s)
: print str_concat ("a(b)") "!"   ' prints a(b)! (quoted parens stay literal)
```

* Blocks may be nested arbitrarily (`(+ (+ 1 2) (+ 3 4))`); empty `()` is a no-op.
* Multiple leftover values are all appended to the parent stack; `stack_clear`, `stack_size`, `and_all`, etc. inside a block act only on that block's own frame.
* Tokens still evaluate right-to-left. Internally the source `)` starts the frame and the source `(` ends it.
* Blocks are single-line and script-expression-only: valid in `:`/`;` lines, `?`/`~` conditions, `%`/`%var` expressions, choice-option conditions, and `EXPECT` test conditions—not in prose, raw `|` lines, or command/object headers. Parentheses inside quoted strings are literal.
* Unmatched `(` / `)` is an error (reported with the offending token's source position) and the line does not execute.
* If `return`, `break`, `continue`, or `yield` exits while block frames are open, those unfinished frames are unwound and their values discarded, restoring the enclosing frame. To return an expression result, close the block before `return`, e.g. `: return (+ 1 1)`.

### Game Control
| Word | Description | Stack Effect |
| :--- | :--- | :--- |
| `goto` | Moves the player to the target room, running `_exit` / `_enter` hooks and the look pipeline (`_before_look` → room body → auto-descriptions → `_after_look`). | `<room>` → (void) |
| `look` | Re-runs the current room's look pipeline without running `_enter`/`_exit`. | (void) → (void) |
| `save` | Saves game state to an optional named slot. | `[<slot>]` → (void) |
| `load` | Loads game state from a named slot. | `<slot>` → (void) |
| `reset` | Restores the game to initial state. | (void) → (void) |
| `quit` | Exits the engine. | (void) → (void) |
| `stack_clear` | Clears all items off the stack. | (all) → (empty) |
| `break` | Exits the innermost active while (`%`) or iterator (`%var`) loop. | (void) → (void) |
| `continue` | Jumps to the next iteration of the innermost active loop. | (void) → (void) |
| `return` | Exits the current command, lifecycle hook, or custom word early. | (void) → (void) |
| `ai` | Sets runtime AI intent resolution mode (`"off"`, `"fallback"`, or `"always"`). No effect without a host `if-ai` resolver. | `<mode>` → (void) |

### Stack & Math Operations
| Word | Description | Stack Effect |
| :--- | :--- | :--- |
| `print` | Pops and outputs the top stack value. | `<val>` → (void) |
| `stack` | Dumps stack contents to output (for debugging). | (void) → (void) |
| `stack_size` | Pushes current number of items on the stack. | (void) → `<count>` |
| `dup` | Duplicates the top stack item. | `<v>` → `<v> <v>` |
| `drop` | Discards the top stack item. | `<v>` → (void) |
| `swap` | Swaps the top two stack items. | `<a> <b>` → `<b> <a>` |
| `over` | Copies the second item on the stack onto the top. | `<a> <b>` → `<a> <b> <a>` |
| `not` | Inverts a boolean (`true` ↔ `false`). | `<bool>` → `<bool>` |
| `and` | Boolean AND of two booleans. | `<b1> <b2>` → `<bool>` |
| `or` | Boolean OR of two booleans. | `<b1> <b2>` → `<bool>` |
| `and_all` | Boolean AND of all booleans currently on the stack. | `<b1>..<bN>` → `<bool>` |
| `or_all` | Boolean OR of all booleans currently on the stack. | `<b1>..<bN>` → `<bool>` |
| `and_n` | Pops count `N`, then boolean AND of `N` booleans. | `<N> <b1>..<bN>` → `<bool>` |
| `or_n` | Pops count `N`, then boolean OR of `N` booleans. | `<N> <b1>..<bN>` → `<bool>` |
| `+` | Adds top two numbers. | `<n1> <n2>` → `<sum>` |
| `-` | Subtracts second from first (`n1 - n2`). | `<n1> <n2>` → `<res>` |
| `*` | Multiplies top two numbers. | `<n1> <n2>` → `<res>` |
| `/` | Divides first by second (`n1 / n2`). | `<n1> <n2>` → `<res>` |
| `mod` | Remainder (`n1 % n2`). | `<n1> <n2>` → `<rem>` |
| `min` | Smaller of two numbers. | `<n1> <n2>` → `<min>` |
| `max` | Larger of two numbers. | `<n1> <n2>` → `<max>` |
| `floor` | Largest integer `<= num`. | `<num>` → `<int>` |
| `abs` | Absolute value. | `<num>` → `<num>` |
| `time_ms` | Pushes a monotonic timestamp in milliseconds (zero point unspecified; use differences). Returns `-1` on targets without a clock (Z-machine, Glulx). | (void) → `<number>` |
| `=` | Equality check (`true` if equal, `false` otherwise). | `<v1> <v2>` → `<bool>` |
| `!=` | Inequality check (`true` if not equal, `false` otherwise). | `<v1> <v2>` → `<bool>` |
| `>` | Greater-than check (`n1 > n2`). | `<n1> <n2>` → `<bool>` |
| `<` | Less-than check (`n1 < n2`). | `<n1> <n2>` → `<bool>` |
| `>=` | Greater-or-equal check (`n1 >= n2`). | `<n1> <n2>` → `<bool>` |
| `<=` | Less-or-equal check (`n1 <= n2`). | `<n1> <n2>` → `<bool>` |
| `random` | Generates random integer between min and max. | `<min> <max>` → `<int>` |
| `pick` | Pops count `N`, then pops `N` values and pushes one randomly. | `<N> <v1>..<vN>` → `<val>` |
| `to_number` | Converts a number or numeric string to a number; invalid values push `ERROR`. Integer-only on Z-machine. | `<value>` → `<number\|ERROR>` |

### String Operations
| Word | Description | Stack Effect |
| :--- | :--- | :--- |
| `str_concat` | Concatenates two values as strings. | `<s1> <s2>` → `<str>` |
| `str_contains` | Checks if `haystack` contains `needle`. | `<haystack> <needle>` → `<bool>` |
| `str_len` | Returns character (rune) length of string. | `<str>` → `<int>` |
| `str_lower` | Converts string to lowercase (ASCII + `ÄÖÜ`). | `<str>` → `<str>` |
| `str_upper` | Converts string to uppercase (ASCII + `äöü`). | `<str>` → `<str>` |
| `str_trim` | Removes leading/trailing whitespace. | `<str>` → `<str>` |
| `str_starts_with` | Checks whether the string starts with `prefix`. | `<str> <prefix>` → `<bool>` |
| `str_ends_with` | Checks whether the string ends with `suffix`. | `<str> <suffix>` → `<bool>` |
| `str_split` | Splits on a separator and pushes pieces (first piece on top) for `%var` loops; empty separator returns the whole string. | `<str> <sep>` → `<piece>...` |

### Variables, Inventory & Objects
| Word | Description | Stack Effect |
| :--- | :--- | :--- |
| `set` | Sets variable (`$var` bubbles up to nearest defined scope with copy-on-write on inherited vars, `@obj$var`, `$$var`, `#r$var`, or `&temp`) to value. | `<value> <key>` → (void) |
| `get` | Retrieves value of variable (pushes 0 if undefined). | `<key>` → `<val>` |
| `unset` | Removes a stored variable override so authored or inherited defaults apply again; deletes temp variables. | `<key>` → (void) |
| `player_take` | Adds item to active player's inventory / increments quantity. | `<item>` → (void) |
| `player_drop` | Removes 1 from inventory and drops into current room. | `<item>` → (void) |
| `player_use` | Consumes 1 item from inventory (hides item when count reaches 0). | `<item>` → (void) |
| `player_set` | Switches the active player character (`$_player`) to `@actor` (updates `$_room` and inventory). | `<@actor>` → (void) |
| `player_has` | Checks if active player possesses item in inventory. | `<item>` → `<bool>` |
| `exists` | True if reference is defined: `#room`, `@obj` (defined anywhere), or variable (`$var`/`@obj$var`/`#room$var`, bubble-up). `&temp` holding a constructed ref string resolves first. | `<ref>` → `<bool>` |
| `player_inventory` | Pushes refs to all direct inventory items for `%var` loops (e.g. drop-all); bare name = stack (default). | (void) → `<item>...` |
| `player_inventory_print` | Displays player inventory: bare name per item, `name (xN)` when amount > 1. Displayed names use the object's authored `$ _name` (including inherited `< parent`/`_object` names) when set, otherwise `_` is rendered as spaces (e.g. `@silver_key` shows as `silver key`). | (void) → (void) |
| `room_name` | Pushes the display name of a room reference (`$ _name` or humanized room id). | `<#room>` → `<string>` |
| `object_name` | Pushes the display name of an object reference (`$ _name`, inherited `< parent`/`_object` name, or humanized canonical id). | `<@obj>` → `<string>` |
| `current_room_name` | Pushes the current room's display name (same as `$_room_name`). | (void) → `<string>` |
| `current_object_name` | Pushes the active object's display name (same as `$_object_name`; empty outside object context). | (void) → `<string>` |
| `object_move` | Moves object into a `#room`, `#_hidden`, or another object (`@parent`, including `$_player`) and sets amount to 0. Rejects cycles and hiding active player. | `<@obj> <#room\|@parent>` → (void) |
| `object_hide` | Moves object to `#_hidden` (inaccessible everywhere). Rejects active player. | `<@obj>` → (void) |
| `object_show` | Restores object to its home room (or current room for global objects). | `<@obj>` → (void) |
| `object_parent` | Pushes the object's direct parent (`@parent`, `#room`, or `#_hidden`). | `<@obj>` → `<parent>` |
| `object_holder` | In MUD mode, pushes the canonical lowercase username (`$_mud_user`) holding a unique `@*` object, or `""` otherwise. | `<@obj>` → `<string>` |
| `object_inside` | True if the ancestor (object or room) is anywhere in the object's parent chain. | `<@obj> <@ancestor\|#room>` → `<bool>` |
| `object_count` | Pushes the number of direct children of an object. | `<@obj>` → `<n>` |
| `object_children_print` | Prints an object's direct children, one per line (like `player_inventory_print`), using display names (`$ _name` or humanized fallback). | `<@obj>` → (void) |
| `object_children` | Pushes refs to all direct children (first on top) for `%var` loops: `%item object_children @chest`; bare name = stack (default). | `<@obj>` → `<child>...` |
| `objects_here` | Pushes refs to all direct occupants of the current room (state-placed, authored default, and room-local objects; first on top) for `%var` loops. | (void) → `<obj>...` |
| `object_moved` | Pushes `true` when the object's current direct parent differs from its authored initial location (`$ _location` default, else defining room, else `#_hidden`). Direct-parent only: moving a container does not mark its contents moved. Errors on undefined refs. | `<@obj>` → `<bool>` |
| `object_describe` | Prints the object's description using the same full section execution as typing the object's name alone, with no visibility/filtering logic of its own. Errors on undefined refs. | `<@obj>` → (void) |

### Interactive Inputs
Prompts use `> <type$var>` (persistent) or `> <type&var>` (temporary). Numeric types accept an optional `:min..max` range.

| Prompt Syntax | Description |
| :--- | :--- |
| `> <text$var> Prompt` | Pauses and reads a full line of text into `$var` / `&var`. |
| `> <word$var> Prompt` | Prompts until a single word is entered. |
| `> <number$var[:min..max]> Prompt` | Prompts until an integer (optionally within `[min, max]`) is entered. |
| `> <float$var[:min..max]> Prompt` | Prompts until a float (optionally within `[min, max]`) is entered. |
| `> <password$var> Prompt` | Reads input with characters masked and stores a SHA-512 prehash; MUD account storage adds a per-user random salt + PBKDF2-HMAC-SHA256. |

---

## 5. System Variables

* `$_room`: Current room reference (e.g. `#kitchen`).
* `$_object`: Current active object reference (e.g. `@key`) inside object commands, guards, descriptions, and `< parent`/`_object` templates.
* `$_name`: Display name of the current script context: the active object's `$ _name` inside object context, otherwise the current room's `$ _name`, falling back to the humanized canonical identifier. Empty outside room/object context. Display-name metadata is authored as `$ _name "..."` in a room or object definition, is not persisted in save state, and supports inheritance through `< parent` (and the implicit `_object` fallback). Explicit scoped reads `@obj$_name`, `#room$_name`, and `#room@obj$_name` work everywhere.
* `$_room_name`: Display name of the current room (authored `$ _name` or humanized room identifier), even inside object context.
* `$_object_name`: Display name of the active object context, or empty string outside object context.
* `$_focus`: Last object explicitly referenced by the player (e.g. `@mara`). When a later command omits the object, the engine tries that object's commands as a fallback. Cleared on room changes. Read-only; stored in the active state file.
* `$_location`: Parent pointer of an object (`#room`, `#_hidden`, or another object such as `@_player` / `@chest` / `#hall@chest`), prefixed (`@key$_location`) or bare inside an object/template. Declare an object's starting parent with `$ _location @chest` (or `$ _location #intro` inside `objects/_player.if` to choose the starting room); state written by movement words overrides the authored default. Scope follows the chain transitively, stopping at closed containers (`$open false` / `$ _open false`).
* `$_amount`: Current inventory stack count for an item (`@coins$_amount` or bare `$_amount` inside an object/template).
* `$_mud`: Target flag: `"true"` in multiplayer MUD mode, `"false"` otherwise. Exactly one of `$_go`, `$_js`, `$_c`, `$_z`, `$_glulx`, `$_php`, `$_mud` is true.
* `$_player` / `$_player_name`: Active player object ref (default `@_player`) and its display name (MUD user display name fallback if `@_player` has no authored `$_name`).
* `$_mud_user`: Canonical lowercase username of the logged-in player in MUD mode (`""` otherwise).
* `$_go`: Target flag: `"true"` on the Go interpreter/runtime in single-player mode (CLI, Web Server, WASM, embedded); `"false"` in MUD mode and on compiled targets.
* `$_js`: Target flag: `"true"` when compiled to ES5 JavaScript.
* `$_c`: Target flag: `"true"` when compiled to ANSI C89.
* `$_z`: Target flag: `"true"` when compiled to Z-machine (Z-code).
* `$_glulx`: Target flag: `"true"` when compiled to Glulx.
* `$_input`: Trimmed raw input line entered by the player for the current turn (empty string `""` before the first input or after reset; Z-Machine lowercases ASCII per VM spec).
* `$_prompt`: Input prompt indicator (default `"> "`).
* `$_status`: Config key (`$ _status true` in `config.if`): on C89/Go plain-text targets only, enables running `^ _status` and printing its output as a regular line before each prompt. Unset or any value other than `true` skips the callback entirely; Z-Machine, Glulx and JS use their native status destinations whenever `^ _status` is defined.
* `$_message_unknown_command`: Message printed on unrecognized input. The engine is silent when unset/empty (no built-in default); starter games set e.g. `"No command recognized."`.
* `$_message_empty_input`: Message printed on empty input. Silent when unset/empty.
* `$_message_inventory_empty`: Message printed when inventory is empty. Silent when unset/empty.
* `$_message_inventory_header`: Header preceding inventory items. Silent when unset/empty (items still print).
* `$_message_contents_empty`: Message printed when a container is empty. Silent when unset/empty.
* `$_message_current_room`: Message printed by the built-in `room` command, e.g. `"ROOM: $_room_name .. ."`. Silent when unset/empty.
* `$_message_mud_disabled`: Message when a single-player command is run in MUD (`&_command` holds the command; legacy `%s` also substituted in the Go engine). Silent when unset/empty.
* `$_message_object_not_found`: Near-miss message when a verb used on some object is aimed at an object not in scope (`take dragon`; `&_command` = verb, `&_object` = requested words). Falls back to `_message_unknown_command` when unset.
* `$_message_cant_do_that`: Near-miss message when an in-scope object has no such command (`kick duck`; `&_object` = object, `&_command` = leftover words). Falls back to `_message_unknown_command` when unset.
* `$_message_missing_object`: Near-miss message when a verb used on some object is given no object (`take`; `&_command` = verb). Falls back to `_message_unknown_command` when unset.
* `$_message_ambiguous`: Message when 2+ distinct objects tie for a command (`&_objects` = comma-separated names, `&_command` = matched verb; use the `ambiguous_objects` word in a `!_on_ambiguous` hook). Falls back to `_message_unknown_command` when unset.

All `_message_*` values are executable one-line `.if` text (so `..` glue, `$_room`, `$_room_name`, `$_name`, `&_command`, `&_object`, `&_objects` work) or a `!_hook` reference such as `!_on_ambiguous` naming an internal `! _...` command in `commands.if` / `commands/*.if` (players cannot trigger those directly).

### Display Names (`$ _name`)

Rooms and objects can declare an optional player-facing label:

```text
' data/rooms/dorfplatz.if
$ _name "Der Dorfplatz von Rabental"
<# bold #>$_name <# /bold #>
```

```text
@ rostschluessel
    $ _name "rostiger Eisenschlüssel"
```

When `$ _name` is unset or empty, the engine falls back to the humanized canonical identifier (`@silver_key` → `silver key`, `#dorfplatz` → `dorfplatz`). Object `_name` values inherit through `< parent` templates and the implicit `_object` fallback; room and object names never bubble into each other. Display names are presentation-only metadata: they are never persisted in save files and never affect parsing, aliases, object matching, or state keys. Inventory listings, container contents, ambiguity/near-miss messages, and `room_name` / `object_name` / `current_room_name` / `current_object_name` use display names. All compiled targets (C89, ES5 JS, Z-Machine, Glulx) implement the same rules (conformance case `27_display_names`).
* `$_tags`: Enables `<# ... #>` output commands (presentation styles/colours, engine tags, web/media annotations) when `"true"` (default `true`). Set `"false"` or pass `--tags=false` for clean plain output. CLI/compiler flags `--tags=true|false` override the config value.
* `$_describe_room_objects`: Default `true`. When `true`, each room render prints one blank line followed by the descriptions of all visible direct occupants of the current room (same order as `objects_here`). Objects whose description renders nothing fall back to their display name. Set to `false` to disable room object auto-descriptions.
* `$_describe_dropped_objects`: Default `false`. When `true`, each room render prints one blank line followed by the descriptions of direct room occupants whose current parent differs from their authored initial location (`object_moved`). The scaffold project sets this to `true`. If both describe flags are true, each object prints once. No blank line is printed when no objects are described.
* `$_id`: Stable game identifier from `$ _id "my-game"` in `config.if` (sanitized), or an 8-character hash fallback when unset. Used for browser storage namespaces (`if:<id>:...`) and available to scripts.
* `$_mud_describe_room_players`: Default `true`. In MUD mode, automatically lists other online players in the current room. Set `false` to customize listing with `mud_players_here`.
* `$_mud_shared_drop_on_logout`: Default `false`. In MUD mode, returns held `@*` objects to their authored defaults on logout/timeout.
* `$_language`: Default language code (default `"EN"`).
* `$_debug`: Toggles debug mode (`"true"` / `"false"`).

> **Note**: System variables starting with `$_` are protected and read-only.

---

## 6. Custom Words (`^`) & Callbacks

### Custom Words (`^`)
Define reusable words in `data/words.if`, `data/words/*.if`, inside rooms, or inside `@ objects` (inherited via `< parent` and the implicit `_object` fallback).

* **Input Variables & Variadic `...`:** Declare fixed stack inputs right on the `^` header using `&var` (any type) or `<type&var>` (`number`, `integer`/`int`, `float`, `string`/`text`, `boolean`/`bool`, `room`, `object`, `word`). Inputs are popped from the caller's stack left-to-right (matching right-to-left call syntax), validated at runtime, and automatically saved/restored around the call.
  Append `...` as the last token on the `^` header (`^ count_args ...` or `^ boost &x ...`) to move all remaining items (0 or more) from the caller's current stack frame into the word's stack (variable refs in that slice are resolved in the caller's context before binding any leading `&` variables). Start lines that operate on those items with `;` (`:` clears the frame). Because `?`, `~`, `%`, and `%var` clear the stack before evaluating their expressions, they cannot inspect the received `...` items—use `;` lines for direct stack operations and store any state you need in `&` variables.
  ```if
  ^ heal &amount
      : set $hp + $hp &amount

  ^ sub_pair <number&a> <number&b>
      : - &a &b

  ^ count_args ...
      & cnt 0
      ; set &cnt stack_size
      : &cnt
  ```
* **Isolated Per-Word Stack:** Each fixed-arity custom word runs with its own isolated stack. Inside the word, `:` clears only that word's stack (down to the caller's base for variadic words) and `;` preserves it across lines (e.g. for multi-value returns). `?`, `~`, `%`, and `%var` also clear the current word stack before evaluating their expression. When the word finishes (or hits `return`), any items left on its stack remain for/are appended onto the caller's stack.

### Callbacks
Define optional engine-only lifecycle hooks in `data/words.if` or `data/words/*.if` using `^ _<hook_name>` (no input variables) to run logic at specific engine cycles:
* `^ _load`: Executed on game start, reset, or load.
* `^ _status`: Optional status-line text. Native on Z-Machine (upper window) and Glulx (Glk TextGrid), sent to host `onStatus` on JS, and printed as a regular line before the prompt on C/Go only when `config.if` sets `$ _status true` (otherwise skipped entirely). Keep it to one line; do not prompt for input inside it.
* `^ _before_input`: Runs before waiting for player input.
* `^ _after_input`: Runs immediately after receiving player input.
* `^ _before_output` / `^ _after_output`: Hook before and after cycle text output.
* `^ _before_look` / `^ _after_look`: Wrap every room-render ("look") pipeline: initial start/reset, `goto`, and explicit `look`. Order is `_before_look` → room body → auto-descriptions (if configured) → `_after_look`. If a room body triggers `goto`, the old room's auto-descriptions and `_after_look` run before leaving (callback pairing preserved).
* `^ _before_known_command` / `^ _after_known_command`: Hook around valid recognized commands.
* `^ _before_unknown_command` / `^ _after_unknown_command`: Hook around unrecognized commands.
* `beforeUnknownCommand.if` / `afterUnknownCommand.if`: Hook around invalid/unrecognized commands.

---

## 7. Multiplayer MUD Commands
In MUD mode, players interact using chat/account commands, while scripts invoke `mud_*` Forth words (`mud_say`, `mud_emote`, `mud_broadcast`, `mud_whisper`, `mud_give`, `mud_online`, `mud_players_here`, `mud_create_user`, `mud_login`, `mud_logout`, `mud_change_password`, `mud_change_username`, `mud_delete_user`):
* `say <message>` (`mud_say`): Broadcast to everyone in current room.
* `' <action>` (`mud_emote`): Emote action (e.g. `' waves`).
* `mud_broadcast <message>`: Broadcast room-wide narration without a player prefix.
* **Shared world state (`$*`, `@*`)**: Declare shared variables with `$* name value` (top-level of `variables.if`, rooms, or objects) and unique shared objects with `@* name` (referenced normally via `$` and `@`). Stored in memory on the server and persisted in plain-text shards under `save/<game>/_world/` (`variables.if`, `rooms/<room>.if`, `objects/<obj>.if`); reset via `if-mud-server -reset-world`. Command turns are serialized on the server so multi-step read-modify-write scripts are atomic. Held `@*` objects use `@_player:<user>` (queryable via `object_holder`, optionally released on logout/timeout via `$ _mud_shared_drop_on_logout true`). Outside MUD mode, `$*` and `@*` degrade to ordinary local `$`/`@` state.
* `whisper <user> <message>` (or `@<user> <message>`, `mud_whisper`): Private message to player.
* `give <user> <item> [amount]` (`mud_give`): Transfer items or currency to another player.
* `online` (`mud_online`): List active players online.
* `mud_players_here`: Push display names of other online players in the current room for `%p mud_players_here` loops.
* Account management: `mud_create_user`, `mud_login`, `mud_logout`, `mud_change_password`, `mud_change_username`, `mud_delete_user`. Usernames match `^[a-zA-Z0-9._-]{3,20}$`; account/save files use the lowercase canonical username (`users/<game>/<username>`, `save/<game>/<username>.if`) while `_name` stores the original mixed-case display spelling. Administrators can manage an existing account offline with `if-mud-server -game <dir> --set-password <username> <new-password>` (rotates salt, invalidates live sessions) or `--set-name <username> <new-name>` (renames account + save file, updates `_name`, invalidates live sessions). Account files store only `_name`, `_salt`, `_hash` (PBKDF2-HMAC-SHA256), `_created`, and `_last_login` (Unix epoch seconds). Failed-login throttling is in RAM only (3 failures / 5-minute lockout; resets on restart or salt change), and a new login closes older sessions for the same canonical username. Server HTTP/HTTPS (`-port`, optional `-tls-port` with `-tls-cert`/`-tls-key`), proxy awareness (`-trust-proxy`), API rate limiting (in-memory per-IP + global), and idle session cleanup (`-session-timeout`) use the Go standard library only.

---

## 8. Build Tags & Distribution

The engine supports Go build tags (`-tags`) to configure release builds and security:

| Build Tag | Description |
| :--- | :--- |
| `dev` | Enables dev builds with `--debug` runtime flag (live variable inspection `$var`, mutation `$var val`, room teleportation `#room`, scope dumps `$`, stack inspection `_stack`, developer commands `_save`, `_load`, `_reset`, `_inventory`, room JSON dumps, unsuppressed logs, and disk-backed `_current.if` active state). `--debug` is refused at startup for encrypted (embedded) games — debug the plain `data/` source instead. Omitted in production builds; normal CLI play keeps active state in RAM while explicit `save`/`load` slots, `--cmd`, `--session`, and `--reset` persist to disk. |
| `embedded` | Loads game assets from an in-memory encrypted `assets.blob` archive generated by `if-encrypt`. Only engine-readable story files are packaged; `data/server/` host assets, save state, tests, build outputs, and hidden metadata are excluded. |

### Useful Build Commands
* **Unified Dev Binary:** `go build -tags dev -o if-lang ./cmd/if-lang`
* **Run Dev CLI with Debug:** `./if-lang --debug`
* **Scaffold Project:** `./if-lang --new <name>`
* **Static Story Linter:** `./if-lang --check [dir]`
* **Start Language Server (LSP):** `./if-lang --lsp` (or standalone `if-lsp`)
* **Standalone LSP Binary (for VS Code & Zed Extensions):** `go build -ldflags="-s -w" -o if-lsp ./cmd/if-lsp`
* **Production Standalone Release (Encrypted & Embedded):** encrypt your game with `if-encrypt` to `pkg/engine/assets.blob`, then `go build -tags embedded -o if-cli-embedded ./cmd/if-cli`
* **WebAssembly (WASM):** `GOOS=js GOARCH=wasm go build -tags embedded -o if-wasm.wasm ./cmd/if-wasm` and assemble the player shell (`pkg/wasm/index.html`, `pkg/web/static/if.js`, `wasm_exec.js`)

---

## 9. Static Linter & Language Server (LSP)

The engine includes a built-in static analyzer (`pkg/lint`) and Language Server Protocol implementation (`pkg/lsp`) for `.if` and `.iftest` projects. To keep the standard single-player executable (`if-cli`) lean, the linter and LSP are **only** included in the unified dev binary (`if-lang`) and the lightweight standalone `if-lsp` binary. Neither `if-vscode` nor `if-zed` bundles `if-lsp`; install `if-lsp` or `if-lang` separately on `PATH` (lookup order: `if-lsp`, then `if-lang --lsp`).

### Static Linter (`if-lang --check`)
Run `./if-lang --check [dir]` to validate all `.if` files in a project:
* Verifies `#room` targets exist in `rooms/`.
* Verifies `@object` references and `< Parent` templates exist in `objects/` or the current room.
* Checks `:` / `;` / `?` / `~` / `%` script lines for unknown Forth words and right-to-left stack underflows.
* Flags mutations of read-only `$_` system variables via `set`.
* Flags orphan `~` (else/elseif) blocks without a matching `?` conditional.
* Validates `! command <number$var>` parameter placeholders.

### Editor Extensions & LSP (`if-lsp` / `if-lang --lsp`)
Both `if-vscode` and `if-zed` communicate with `if-lsp` (or `if-lang --lsp`) over `stdio` JSON-RPC 2.0 and provide:
* Live inline error, warning, and advisory story diagnostics (missing rooms/objects, undefined variables, stack underflows, unreachable/dead-end rooms, and dimmed unused variables/words/global objects).
* Scope- and context-aware autocomplete for `#` rooms, compound refs (`#room$var`, `#room@obj$var`, `@obj$var`), `@` objects & `< parent` inheritance, `$` / `$$` / `&` / `$_*` variables, `^`/`~` custom words, built-in Forth words, `<# ... #>` tags, `.iftest` directives, and block snippets.
* Hover tooltips with Forth stack signatures, right-to-left evaluation order previews, room connection stats, and command aliases.
* Signature help & inlay hints for built-in RPN ops and custom `^` word parameters.
* Go to Definition, Find All References, Rename Symbol (including room file renames), and Workspace Symbols (`Cmd+T`).
* Quick Fixes (declare undefined variables, create missing room files, and fuzzy typo suggestions).
* Semantic tokens, document formatting, block folding, CodeLens (room reachability, reference counts, `.iftest` runner), and interactive Room Graph preview in VS Code.

---

## 10. Story Tests (`.iftest`)

Projects can carry automated tests in a `test` folder next to `data/` and `save/`, using the `.iftest` extension. Run them with `./if --test [-game <dir>] [--test-dir <dir>] [fileOrDir]` — all `.iftest` files are discovered recursively, each `TEST` runs on a fresh engine with an in-memory save, and the exit code is `1` if any test fails.

```if
TEST ada_bread_job
    : set $$gold 0
    : player_take @bread
    : goto #widow_light
    INPUT give bread to ada
    OUTPUT Tomas job done
    EXPECT = 1 $$job_stage
```

* `:` / `;` / `$` / `&` lines **arrange** state (normal script words like `goto`, `player_take`, `set`); their output is discarded. `%` loop blocks are fed to the interpreter as chunks.
* `INPUT <text>` feeds one player turn through the normal input pipeline.
* `OUTPUT <text>` asserts the output since the previous `INPUT` contains the text (in order, moving cursor). Bare `OUTPUT` collects the following indented lines as expected output.
* `EXPECT <condition>` evaluates a stack condition exactly like a `?` line and fails the test if it is not `true`.
* `? <cond>` / `~ <cond>` / `~` at any level conditionally gate arrange/input/output/expect lines (new `?` starts a new chain).

Design decisions (see the website reference page "Testing (.iftest)" for details): tests live in a `test` folder next to `data/`; each `TEST` runs on a fresh engine with in-memory saves; `OUTPUT` is ordered containment in the output since the last `INPUT` (not exact transcripts); arrange output is discarded; `EXPECT` reuses `?` stack-condition syntax; the first failure stops its test, other tests still run; exit code is `1` if any test fails or no `.iftest` files are found. `--test` runs the Go engine only — multi-backend verification lives in the conformance suite (`testdata/conformance/`).

---

## 11. AI Intent Resolution (`if-ai`)

Native Go hosts (`if-cli`, `if-server`, `if-mud-server`) support optional, fail-open AI intent resolution via the standalone `if-ai` binary and a shared `ai.if` config file placed next to the executable (outside `data/`).
* Host settings in `ai.if` use `_` prefixes (`_mode`: `"off"` | `"fallback"` | `"always"`, `_timeout`, `_bin`); sidecar settings omit `_` (`provider`, `url`, `model`, `api_key_env`, `api_key`, `min_confidence`, `system_prompt`).
* Scripts read `$_ai_mode` / `$$_ai_mode` and change modes with `: ai "<mode>"`. Optional game files: `data/ai/prompt.if` and `_message_ai_resolved` in `data/config.if`.
* See `if-ai/README.md`, `if-website/content/docs/reference/ai-integration.md`, and `if-website/content/docs/reference/if-ai.md` for full details.
