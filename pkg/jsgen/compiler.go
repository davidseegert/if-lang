package jsgen

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/davidseegert/if-lang/pkg/bytecode"
	"github.com/davidseegert/if-lang/pkg/ir"
	"github.com/davidseegert/if-lang/pkg/web"
)

// CompileOptions configures compiling a .if game directory to ES5 JavaScript.
type CompileOptions struct {
	GameDir    string
	OutputPath string
	HTMLPath   string
	BundleHTML bool
	WarnWriter io.Writer
	Tags       *bool // override $ _tags (default true)
}

// CompileResult describes the generated JavaScript (and optional HTML) output.
type CompileResult struct {
	JSSource   string
	HTMLSource string
	Warnings   []string
	OutputPath string
	HTMLPath   string
	NumRooms   int
	NumObjects int
}

// Compile transpiles a .if project directory into a standalone ES5 UMD JavaScript file
// and optionally generates an HTML player sharing pkg/web's unified shell.
func Compile(opts CompileOptions) (*CompileResult, error) {
	if opts.GameDir == "" {
		opts.GameDir = "data"
	}
	// Preload without protocol to resolve config first, then reload with the
	// effective KeepProtocol setting.
	projCfg, err := ir.LoadProject(opts.GameDir)
	if err != nil {
		return nil, err
	}
	tags := projCfg.TagsEnabled()
	if opts.Tags != nil {
		tags = *opts.Tags
	}
	proj, err := ir.LoadProjectWithOptions(opts.GameDir, ir.LoadOptions{KeepProtocol: tags})
	if err != nil {
		return nil, err
	}

	prog := bytecode.Compile(proj, bytecode.CompileOptions{
		TargetName: "JS",
		TargetCaps: ir.CapsJSGen,
		Tags:       tags,
	})

	jsSrc := renderJS(prog)

	if opts.WarnWriter != nil {
		for _, w := range prog.Warnings {
			fmt.Fprintf(opts.WarnWriter, "warning: %s\n", w)
		}
	}

	if opts.OutputPath != "" {
		dir := filepath.Dir(opts.OutputPath)
		if dir != "." && dir != "" {
			if err := os.MkdirAll(dir, 0755); err != nil {
				return nil, err
			}
		}
		if err := os.WriteFile(opts.OutputPath, []byte(jsSrc), 0644); err != nil {
			return nil, err
		}
	}

	var htmlSrc string
	if opts.HTMLPath != "" {
		htmlSrc, err = buildHTMLPlayer(jsSrc, opts, prog.ID)
		if err != nil {
			return nil, err
		}
		dir := filepath.Dir(opts.HTMLPath)
		if dir != "." && dir != "" {
			if err := os.MkdirAll(dir, 0755); err != nil {
				return nil, err
			}
		}
		if err := os.WriteFile(opts.HTMLPath, []byte(htmlSrc), 0644); err != nil {
			return nil, err
		}
	}

	return &CompileResult{
		JSSource:   jsSrc,
		HTMLSource: htmlSrc,
		Warnings:   prog.Warnings,
		OutputPath: opts.OutputPath,
		HTMLPath:   opts.HTMLPath,
		NumRooms:   len(prog.Rooms),
		NumObjects: len(prog.Objs),
	}, nil
}

func buildHTMLPlayer(jsSrc string, opts CompileOptions, gameID string) (string, error) {
	shellHTML, err := web.ReadShellHTML()
	if err != nil {
		return "", fmt.Errorf("read shell html: %w", err)
	}
	shellJS, err := web.ReadShellJS()
	if err != nil {
		return "", fmt.Errorf("read shell js: %w", err)
	}

	var scripts strings.Builder
	if gameID != "" {
		scripts.WriteString("<script>window.IF_GAME_ID = \"" + htmlAttrEscape(gameID) + "\";</script>\n    ")
	}
	if opts.BundleHTML || opts.OutputPath == "" {
		scripts.WriteString("<script>\n")
		scripts.WriteString(escapeInlineScript(jsSrc))
		scripts.WriteString("\n    </script>\n    ")
	} else {
		relJS := opts.OutputPath
		if r, err := filepath.Rel(filepath.Dir(opts.HTMLPath), opts.OutputPath); err == nil {
			relJS = filepath.ToSlash(r)
		}
		scripts.WriteString(`<script src="` + htmlAttrEscape(relJS) + `"></script>` + "\n    ")
	}
	scripts.WriteString("<script>\n")
	scripts.WriteString(escapeInlineScript(shellJS))
	scripts.WriteString("\n    </script>")

	const oldScriptTag = `<script src="if.js"></script>`
	if strings.Contains(shellHTML, oldScriptTag) {
		return strings.Replace(shellHTML, oldScriptTag, scripts.String(), 1), nil
	}
	if idx := strings.LastIndex(strings.ToLower(shellHTML), "</body>"); idx >= 0 {
		return shellHTML[:idx] + "    " + scripts.String() + "\n" + shellHTML[idx:], nil
	}
	return shellHTML + "\n" + scripts.String() + "\n", nil
}

func escapeInlineScript(s string) string {
	// Prevent any literal "</script" inside game strings from closing the HTML <script> element.
	var b strings.Builder
	b.Grow(len(s))
	lower := strings.ToLower(s)
	i := 0
	for {
		idx := strings.Index(lower[i:], "</script")
		if idx < 0 {
			b.WriteString(s[i:])
			break
		}
		b.WriteString(s[i : i+idx])
		b.WriteString(`<` + `\/script`)
		i += idx + len("</script")
	}
	return b.String()
}

func htmlAttrEscape(s string) string {
	r := strings.NewReplacer("&", "&amp;", `"`, "&quot;", "<", "&lt;", ">", "&gt;")
	return r.Replace(s)
}
