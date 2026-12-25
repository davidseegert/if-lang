package phpgen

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

// CompileOptions configures compiling a .if game directory to a standalone PHP
// backend (game.php) and optional vanilla HTML/JS web shell (index.html).
type CompileOptions struct {
	GameDir    string
	OutputPath string
	HTMLPath   string
	SaveDir    string // relative directory next to game.php (default "save")
	MudMode    bool   // bake MUD mode into game.php
	WarnWriter io.Writer
	Tags       *bool // override $ _tags (default true)
}

// CompileResult describes the generated PHP (and optional HTML) output.
type CompileResult struct {
	PHPSource  string
	HTMLSource string
	Warnings   []string
	OutputPath string
	HTMLPath   string
	NumRooms   int
	NumObjects int
	MudMode    bool
}

// Compile compiles a .if project directory into a standalone PHP web backend
// and optionally generates an HTML player sharing pkg/web's vanilla shell.
func Compile(opts CompileOptions) (*CompileResult, error) {
	if opts.GameDir == "" {
		opts.GameDir = "data"
	}
	if strings.TrimSpace(opts.SaveDir) == "" {
		opts.SaveDir = "save"
	}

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

	caps := ir.CapsPHPGen
	targetName := "PHP"
	if opts.MudMode {
		caps = ir.CapsPHPMud
		targetName = "PHP MUD"
	}

	prog := bytecode.Compile(proj, bytecode.CompileOptions{
		TargetName:    targetName,
		TargetCaps:    caps,
		Tags:          tags,
		AllowMudWords: opts.MudMode,
		MudMode:       opts.MudMode,
	})

	phpSrc := renderPHP(prog, opts, tags)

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
		if err := os.WriteFile(opts.OutputPath, []byte(phpSrc), 0644); err != nil {
			return nil, err
		}
	}

	var htmlSrc string
	if opts.HTMLPath != "" {
		htmlSrc, err = buildHTMLPlayer(opts, prog.ID)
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
		PHPSource:  phpSrc,
		HTMLSource: htmlSrc,
		Warnings:   prog.Warnings,
		OutputPath: opts.OutputPath,
		HTMLPath:   opts.HTMLPath,
		NumRooms:   len(prog.Rooms),
		NumObjects: len(prog.Objs),
		MudMode:    opts.MudMode,
	}, nil
}

func buildHTMLPlayer(opts CompileOptions, gameID string) (string, error) {
	shellHTML, err := web.ReadShellHTML()
	if err != nil {
		return "", fmt.Errorf("read shell html: %w", err)
	}
	shellJS, err := web.ReadShellJS()
	if err != nil {
		return "", fmt.Errorf("read shell js: %w", err)
	}

	endpoint := "game.php"
	if opts.OutputPath != "" && opts.HTMLPath != "" {
		if rel, err := filepath.Rel(filepath.Dir(opts.HTMLPath), opts.OutputPath); err == nil && rel != "" {
			endpoint = filepath.ToSlash(rel)
		}
	} else if opts.OutputPath != "" {
		endpoint = filepath.Base(opts.OutputPath)
	}

	mudLit := "false"
	if opts.MudMode {
		mudLit = "true"
	}

	driverJS := fmt.Sprintf(`(function () {
    'use strict';
    var ENDPOINT = %q;
    var MUD_MODE = %s;
    var GAME_ID = %q;
    var SID_KEY = 'if:' + (GAME_ID || 'default') + ':sid';

    function getSid() {
        if (MUD_MODE) return '';
        try {
            return window.localStorage ? (window.localStorage.getItem(SID_KEY) || '') : '';
        } catch (e) {
            return '';
        }
    }

    function setSid(sid) {
        if (MUD_MODE || !sid) return;
        try {
            if (window.localStorage) window.localStorage.setItem(SID_KEY, sid);
        } catch (e) { }
    }

    function postAction(action, payload, cb) {
        var xhr = new XMLHttpRequest();
        xhr.open('POST', ENDPOINT + '?action=' + encodeURIComponent(action), true);
        xhr.setRequestHeader('Content-Type', 'application/json');
        if (!MUD_MODE) {
            var sid = getSid();
            if (sid) xhr.setRequestHeader('X-IF-Session', sid);
        }
        xhr.onreadystatechange = function () {
            if (xhr.readyState !== 4) return;
            if (xhr.status >= 200 && xhr.status < 300) {
                try {
                    cb(null, JSON.parse(xhr.responseText));
                } catch (e) {
                    cb(e, null);
                }
            } else {
                cb(new Error('HTTP ' + xhr.status), null);
            }
        };
        xhr.send(JSON.stringify(payload || {}));
    }

    function getAction(query, cb) {
        var xhr = new XMLHttpRequest();
        xhr.open('GET', ENDPOINT + '?' + query, true);
        xhr.onreadystatechange = function () {
            if (xhr.readyState !== 4) return;
            if (xhr.status >= 200 && xhr.status < 300) {
                try {
                    cb(null, JSON.parse(xhr.responseText));
                } catch (e) {
                    cb(e, null);
                }
            } else {
                cb(new Error('HTTP ' + xhr.status), null);
            }
        };
        xhr.send();
    }

    var cursor = 0;
    var pollTimer = null;
    var uiRef = null;
    var busy = false;
    var queue = [];

    function applyResponse(data) {
        if (!data || !uiRef) return;
        if (data.sid) setSid(data.sid);
        if (typeof data.cursor === 'number' && data.cursor > cursor) {
            cursor = data.cursor;
        }
        if (data.output) {
            uiRef.onOutput(data.output);
        }
        if (typeof data.status === 'string') {
            uiRef.onStatus(data.status);
        }
        if (data.choices && data.choices.length > 0) {
            uiRef.onChoices(data.choices);
        } else {
            uiRef.onClearChoices();
        }
    }

    function schedulePoll() {
        if (!MUD_MODE) return;
        if (pollTimer) clearTimeout(pollTimer);
        pollTimer = setTimeout(function () {
            getAction('action=poll&cursor=' + encodeURIComponent(String(cursor)), function (err, data) {
                if (!err && data) {
                    if (typeof data.cursor === 'number' && data.cursor > cursor) {
                        cursor = data.cursor;
                    }
                    if (data.output && uiRef) {
                        uiRef.onOutput(data.output);
                    }
                }
                schedulePoll();
            });
        }, 1200);
    }

    function drainQueue() {
        if (busy || queue.length === 0) return;
        busy = true;
        var next = queue.shift();
        var body = { input: next, cursor: cursor };
        if (!MUD_MODE) {
            var sid = getSid();
            if (sid) body.sid = sid;
        }
        postAction('input', body, function (err, data) {
            busy = false;
            if (!err && data) {
                applyResponse(data);
            } else if (err && uiRef) {
                uiRef.onOutput('Connection error: ' + err.message + '\n');
            }
            drainQueue();
        });
    }

    var phpDriver = {
        start: function (ui) {
            uiRef = ui;
            var body = { cursor: cursor };
            if (!MUD_MODE) {
                var sid = getSid();
                if (sid) body.sid = sid;
            }
            postAction('start', body, function (err, data) {
                ui.onReady();
                if (!err && data) {
                    applyResponse(data);
                    schedulePoll();
                } else if (err) {
                    ui.onOutput('Failed to start game: ' + err.message + '\n');
                }
            });
        },
        sendInput: function (val) {
            queue.push(val);
            drainQueue();
        }
    };

    if (window.IFShell && typeof window.IFShell.mount === 'function') {
        window.IFShell.mount(phpDriver, { persistSession: false, gameId: GAME_ID });
    }
})();`, endpoint, mudLit, gameID)

	var scripts strings.Builder
	scripts.WriteString("<script>window.IF_MANUAL_BOOT = true;")
	if gameID != "" {
		scripts.WriteString(" window.IF_GAME_ID = \"" + htmlAttrEscape(gameID) + "\";")
	}
	scripts.WriteString("</script>\n    <script>\n")
	scripts.WriteString(escapeInlineScript(shellJS))
	scripts.WriteString("\n    </script>\n    <script>\n")
	scripts.WriteString(escapeInlineScript(driverJS))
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
