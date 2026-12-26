# if-lang

A zero-dependency Go (standard library only) engine, scripting runtime, and toolchain for **Interactive Fiction** (`.if`) adventures.

Website & Documentation: <https://if-lang.org/> · **Downloads:** [if-lang.org/download](https://if-lang.org/download/) · [Latest GitHub Release](https://github.com/davidseegert/if-lang/releases/latest)

```text
' rooms/tavern.if (line-oriented, indentation-sensitive .if script)
A warm fire crackles in the hearth. You have $$coins gold coins.
? has @lantern
    Your brass lantern casts a steady glow across the oak tables.
~
    Shadows gather in the corners of the room.

! north
    You step out into the cobblestone street.
    : goto #street

@ innkeeper , barkeep old_tom
    A cheerful host polishing pewter tankards.
    ! talk
        > What would you like to ask Tom?
          1 Buy a lantern (2 coins)
            ? >= $$coins 2
                : set $$coins - 2 $$coins
                : take @lantern
                Tom hands you a lit brass lantern.
            ~
                "Come back when you have 2 gold, traveler."
          2 Leave him be
            You nod politely and step back.
```

## Runtimes & Features Overview

Write your story once in `.if` files and run or compile it across multiple targets:

| Target / Tool | Binary / Flag | Best For | Key Capabilities |
| :--- | :--- | :--- | :--- |
| **CLI** | `if-cli` / `if-lang` | Terminal play & scripting | Pure text terminal I/O, local file saves, renders style tags as ANSI on TTY (`NO_COLOR` respected) and drops web/media tags, optional `--debug` inspection in `if-lang`. |
| **Embedded CLI** | `if-cli` (`-tags embedded`) | Single-binary distribution | Packages `data/` into `assets.blob` encrypted with AES-256-GCM (`if-encrypt`) for spoiler-free distribution. |
| **Z-Machine** | `if-zcode` / `if-lang --zcode` | Retro & cross-platform interpreters | Direct Go compiler emitting standard `.z5` / `.z8` story files for Frotz, `dfrotz`, Gargoyle, etc. Supports rooms, objects, inheritance, aliases, choices, loops, Unicode/umlauts, and `@save`/`@restore`. |
| **Glulx (`.ulx`)** | `if-glulx` / `if-lang --glulx` | Modern IF interpreters (32-bit + floats) | Direct Go compiler emitting **Glulx 3.1.2** binaries with Glk 0.7.5 Unicode I/O, 32-bit integers, IEEE-754 floats, full-memory `@save`/`@restore`/`@restart`, and no 64 KB RAM cap. |
| **ANSI C89** | `if-c` / `if-lang --c` | Maximum native portability | Self-contained, dependency-free **C89** transpiler (`cc -std=c89 -pedantic -Wall -Wextra -Werror game.c -lm`) compiling to native binaries on Linux, macOS, Windows, BSD, DOS, and embedded targets. |
| **ES5 JavaScript (UMD)** | `if-js` / `if-lang --js` | Browsers, `file://`, Node.js, embedded VMs | Compiles `.if` stories into a zero-dependency **ES5 UMD** `game.js` (and optional bundled HTML player sharing `pkg/web`'s shell) with `localStorage` or host-injected JSON saves. |
| **Web Server (HTML/Multimedia)** | `if-server` / `if-lang --server` | Rich browser & visual-novel games | Hosted HTTP REST API + vanilla HTML/JS/CSS client with split-screen graphics (`<# show_canvas #>`, `<# image #>`, `<# clear_canvas #>`), looping music & SFX (`<# play_music #>`, `<# play_sound #>`), and clickable choice buttons (`<# choice #>`). |
| **WebAssembly** | `if-wasm` | Static web hosting | Runs the full engine + HTML/multimedia UI client-side in the browser with `localStorage` saves and encrypted `assets.blob`. |
| **Multiplayer MUD** | `if-mud-server` / `if-mud-client` | Shared-world multiplayer | Session-based REST server + terminal client with user accounts, password hashing, room broadcasts, `say`/`do`/`'` emotes, and `@user` whispers. |
| **Developer Tooling** | `if-lang --check`, `if-lang --new`, `if-lsp` | Authoring & CI | Static story linter (broken links, stack underflows, unknown words), project scaffolder, and stdio LSP server for [if-vscode](https://github.com/davidseegert/if-vscode) and [if-zed](https://github.com/davidseegert/if-zed). |

### Language Highlights

- **Indentation-Based World Model**: Rooms (`rooms/*.if`), objects (`@name, optional < parent`), inheritance, bag-of-words `!` commands, and `<word$x>` / `<number$x>` placeholders.
- **Right-to-Left Stack & Scoping**: Forth-style `:` / `;` stack execution, `?`/`~` conditionals, `%` conditional & `%var` iterator loops, bubble-up persistent `$` variables, per-turn `&` temp variables, and lifecycle callbacks (`^ _load`, `^ _before_input`, `^ _after_output`, etc.).
- **Multimedia Protocol (`<# ... #>`)**: Embed `<# show_canvas 1024 768 #>`, `<# image path x y #>`, `<# play_music track.mp3 #>`, and `<# play_sound sfx.wav #>` on their own lines. Web and WASM clients render them, while CLI, Z-machine, Glulx, and C89 builds ignore them.

## Quick Start

Install the latest release with Go (requires Go 1.23+):

```bash
go install github.com/davidseegert/if-lang/cmd/if-cli@latest
go install github.com/davidseegert/if-lang/cmd/if-server@latest
go install github.com/davidseegert/if-lang/cmd/if-mud-server@latest
go install github.com/davidseegert/if-lang/cmd/if-lang@latest
go install github.com/davidseegert/if-lang/cmd/if-lsp@latest
# Binaries land in $(go env GOPATH)/bin
```

Or build from source:

```bash
# Run all tests
go test ./...

# Build unified developer binary (all modes + --debug)
go build -tags dev -o if-lang ./cmd/if-lang

# Scaffold a new project (creates ./my_story)
./if-lang --new my_story

# Play your project in the terminal
./if-lang -game my_story

# Validate story files statically
./if-lang --check my_story

# Compile to Z-machine (.z5 / .z8)
./if-lang --zcode -game my_story -out story.z5

# Compile to Glulx 3.1.2 (.ulx)
./if-lang --glulx -game my_story -out story.ulx

# Transpile to portable ANSI C89 (.c) and compile natively
./if-lang --c -game my_story -out story.c
cc -std=c89 -O2 story.c -lm -o my_story

# Compile to ES5 UMD JavaScript (.js) or a single-file HTML bundle
./if-lang --js -game my_story -out game.js
./if-lang --js -game my_story -html story.html -bundle
```

### Standalone Production Binaries

```bash
go build -o if-cli ./cmd/if-cli
go build -o if-server ./cmd/if-server
go build -o if-mud-server ./cmd/if-mud-server
go build -o if-mud-client ./cmd/if-mud-client
go build -o if-encrypt ./cmd/if-encrypt
go build -o if-zcode ./cmd/if-zcode
go build -o if-glulx ./cmd/if-glulx
go build -o if-c ./cmd/if-c
go build -o if-js ./cmd/if-js
go build -ldflags="-s -w" -o if-lsp ./cmd/if-lsp
```

### Common Modes

```bash
./if-lang -game my_story                       # Single-player CLI
./if-lang --server -game my_story -port 8080   # Single-player web server
./if-lang --mud-server -game my_story -port 8080  # Multiplayer MUD server
./if-lang --mud-client                         # Terminal MUD client
./if-lang --lsp                                # Language Server over stdio
./if-lang --zcode -game my_story -out story.z8 -version 8
./if-lang --glulx -game my_story -out story.ulx
./if-lang --c -game my_story -out story.c
./if-lang --js -game my_story -out game.js
```

## Repository Structure

```text
├── cmd/
│   ├── if/             # Unified CLI entrypoint (dev & all modes)
│   ├── if-cli/         # Standalone single-player CLI
│   ├── if-server/      # Standalone single-player web server
│   ├── if-mud-server/  # Standalone multiplayer MUD server
│   ├── if-mud-client/  # Standalone MUD terminal client
│   ├── if-encrypt/     # AES-256-GCM asset encryptor
│   ├── if-lsp/         # Standalone Language Server (LSP)
│   ├── if-wasm/        # WebAssembly target
│   ├── if-zcode/       # Standalone Z-machine (.z5/.z8) compiler
│   ├── if-glulx/       # Standalone Glulx (.ulx) compiler
│   ├── if-c/           # Standalone ANSI C89 (.c) transpiler
│   └── if-js/          # Standalone ES5 UMD JavaScript (.js) compiler
├── pkg/
│   ├── engine/         # Core parser, AST, Forth stack interpreter, storage
│   ├── ir/             # Shared .if compiler AST & loader (Z-machine, Glulx, C89, ES5 JS)
│   ├── lint/           # Static story indexer & validator
│   ├── lsp/            # LSP server implementation
│   ├── zcode/          # ZSCII, Z-machine v5/v8 assembler, runtime, compiler
│   ├── glulx/          # Glulx 3.1.2 assembler, Glk runtime, compiler
│   ├── cgen/           # Self-contained ANSI C89 transpiler & runtime
│   ├── jsgen/          # Self-contained ES5 UMD JavaScript compiler & runtime
│   ├── conformance/    # Unified cross-target conformance test runner
│   ├── scaffold/       # Project generator (--new)
│   └── cli/ server/ mudserver/ mudclient/ web/ encrypt/ wasm/
├── internal/
│   └── testvm/         # Pure-Go Z-machine and Glulx 3.1.2 test VMs
├── testdata/
│   └── conformance/    # Shared .if stories and expected terminal transcripts
└── MANUAL.md           # Developer manual
```

## Ecosystem

| Repository | Description |
| :--- | :--- |
| [**if-lang**](https://github.com/davidseegert/if-lang) | Core Interactive Fiction (`.if`) engine, compilers (C, JS, Z-code, Glulx, WASM), CLI/Web/MUD servers, linter, and LSP |
| [**if-demos**](https://github.com/davidseegert/if-demos) | Playable demo games built with IF (Kontor, Duskhollow, Batavia, Neon Rain, Rabenstein, Visual Novel, Shadow of Eldermere) |
| [**if-ai**](https://github.com/davidseegert/if-ai) | Optional zero-dependency AI intent-resolution sidecar for native `if-lang` hosts |
| [**if-vscode**](https://github.com/davidseegert/if-vscode) | VS Code extension with syntax highlighting and LSP client (requires `if` or `if-lsp` on `PATH`) |
| [**if-zed**](https://github.com/davidseegert/if-zed) | Zed editor extension with tree-sitter grammar and syntax highlighting |
| [**if-skills**](https://github.com/davidseegert/if-skills) | Agent / LLM skills for authoring `.if` games and contributing to the engine |
| [**if-website**](https://github.com/davidseegert/if-website) | Documentation website ([if-lang.org](https://if-lang.org/)) |

## License

`if-lang` is licensed under the [Mozilla Public License 2.0](LICENSE) (MPL-2.0). Modifications to `if-lang` source files must remain open source under MPL-2.0; games and stories you create with `if-lang` (including commercial games shipped with the engine) may be distributed under any license you choose.
