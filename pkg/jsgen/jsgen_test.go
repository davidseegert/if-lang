package jsgen

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/davidseegert/if-lang/pkg/ir"
	"github.com/davidseegert/if-lang/pkg/web"
)

func writeTestProject(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for rel, content := range files {
		p := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func runNodeScript(t *testing.T, workDir, script string) string {
	t.Helper()
	nodePath, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not found in PATH")
	}
	p := filepath.Join(workDir, "test_driver.js")
	if err := os.WriteFile(p, []byte(script), 0644); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(nodePath, p)
	cmd.Dir = workDir
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("node failed: %v\nstderr:\n%s\nstdout:\n%s", err, stderr.String(), stdout.String())
	}
	return stdout.String()
}

func TestKeepProtocolLoadOptions(t *testing.T) {
	dir := writeTestProject(t, map[string]string{
		"rooms/_main.if": "<# show_canvas 800 600 #>\n<# b #>Hello World<# /b #>!\n",
	})

	stripped, err := ir.LoadProject(dir)
	if err != nil {
		t.Fatal(err)
	}
	mainStripped := stripped.Rooms["_main"]
	if len(mainStripped.Body) != 1 {
		t.Fatalf("expected 1 node when stripping protocol, got %d", len(mainStripped.Body))
	}

	kept, err := ir.LoadProjectWithOptions(dir, ir.LoadOptions{KeepProtocol: true})
	if err != nil {
		t.Fatal(err)
	}
	mainKept := kept.Rooms["_main"]
	if len(mainKept.Body) != 2 {
		t.Fatalf("expected 2 nodes when keeping protocol, got %d", len(mainKept.Body))
	}
	tn0, ok := mainKept.Body[0].(ir.TextNode)
	if !ok || len(tn0.Parts) != 1 || tn0.Parts[0].Value != "<# show_canvas 800 600 #>" {
		t.Fatalf("unexpected first node: %#v", mainKept.Body[0])
	}
	tn1, ok := mainKept.Body[1].(ir.TextNode)
	if !ok || len(tn1.Parts) != 1 || tn1.Parts[0].Value != "<# b #>Hello World<# /b #>!" {
		t.Fatalf("unexpected second node: %#v", mainKept.Body[1])
	}
}

func TestES5SyntaxAndNoModernTokens(t *testing.T) {
	shellJS, err := web.ReadShellJS()
	if err != nil {
		t.Fatal(err)
	}
	dir := writeTestProject(t, map[string]string{
		"rooms/_main.if": "Hello ES5\n",
	})
	res, err := Compile(CompileOptions{GameDir: dir})
	if err != nil {
		t.Fatal(err)
	}

	workDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(workDir, "game.js"), []byte(res.JSSource), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(workDir, "if.js"), []byte(shellJS), 0644); err != nil {
		t.Fatal(err)
	}

	// Tokenize JS code (stripping comments/strings/regexes roughly by checking non-string code)
	// and verify vm.Script compiles both cleanly.
	checkScript := `const fs = require('fs');
const vm = require('vm');

function stripStringsAndComments(src) {
    let out = '';
    let i = 0;
    while (i < src.length) {
        const ch = src[i];
        const next = src[i + 1];
        if (ch === '/' && next === '*') {
            i += 2;
            while (i < src.length && !(src[i] === '*' && src[i + 1] === '/')) i++;
            i += 2;
            out += ' ';
        } else if (ch === '/' && next === '/') {
            i += 2;
            while (i < src.length && src[i] !== '\n') i++;
            out += '\n';
        } else if (ch === '\'' || ch === '"') {
            const q = ch;
            i++;
            while (i < src.length && src[i] !== q) {
                if (src[i] === '\\') i++;
                i++;
            }
            i++;
            out += ' "" ';
        } else {
            out += ch;
            i++;
        }
    }
    return out;
}

for (const name of ['game.js', 'if.js']) {
    const src = fs.readFileSync(name, 'utf8');
    new vm.Script(src, { filename: name });
    const stripped = stripStringsAndComments(src);
    for (const bad of [/\bconst\b/, /\blet\b/, /\bclass\b/, /\basync\b/, /\bawait\b/, /=>/, new RegExp(String.fromCharCode(96))]) {
        if (bad.test(stripped)) {
            throw new Error(name + ' contains non-ES5 construct matching ' + bad);
        }
    }
}
console.log('ES5_OK');
`
	out := runNodeScript(t, workDir, checkScript)
	if strings.TrimSpace(out) != "ES5_OK" {
		t.Fatalf("unexpected output: %q", out)
	}
}

func TestUMDSandboxAndFallbackStorage(t *testing.T) {
	dir := writeTestProject(t, map[string]string{
		"config.if":      "$ _title \"Sandbox Quest\"\n",
		"variables.if":   "$ score 10\n",
		"rooms/_main.if": "Room score: $$score\n! bump\n    : set $$score + 5 $$score\n    Score: $$score\n! saveit\n    : save \"s1\"\n    Saved.\n! loadit\n    : load \"s1\"\n! q\n    : quit\n",
	})
	res, err := Compile(CompileOptions{GameDir: dir})
	if err != nil {
		t.Fatal(err)
	}

	workDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(workDir, "game.js"), []byte(res.JSSource), 0644); err != nil {
		t.Fatal(err)
	}

	// Simulate an embedded JS host (QuickJS / Rhino / Duktape) with NO module, NO window, NO localStorage.
	script := `const fs = require('fs');
const vm = require('vm');
const src = fs.readFileSync('game.js', 'utf8');
const sandbox = {};
vm.createContext(sandbox);
vm.runInContext(src + '\n' +
    'var out = "";\n' +
    'var g = IFGame.create({ onOutput: function (s) { out += s; } });\n' +
    'g.start();\n' +
    'g.sendInput("bump");\n' +
    'g.sendInput("saveit");\n' +
    'g.sendInput("bump");\n' +
    'var snap = g.exportState();\n' +
    'g.sendInput("loadit");\n' +
    'g.sendInput("q");\n' +
    'var g2 = IFGame.create({ onOutput: function () {} });\n' +
    'g2.start();\n' +
    'var restored = g2.importState(snap);\n' +
    'var result = JSON.stringify({ out: out, running: g.isRunning(), restored: restored, snap: JSON.parse(snap).room });\n', sandbox);
process.stdout.write(sandbox.result);
`
	out := runNodeScript(t, workDir, script)
	var parsed struct {
		Out      string `json:"out"`
		Running  bool   `json:"running"`
		Restored bool   `json:"restored"`
		Snap     int    `json:"snap"`
	}
	if err := json.Unmarshal([]byte(out), &parsed); err != nil {
		t.Fatalf("unmarshal: %v (%s)", err, out)
	}
	if parsed.Running {
		t.Fatalf("expected game to stop after quit")
	}
	if !parsed.Restored || parsed.Snap != 1 {
		t.Fatalf("expected export/importState to work, got restored=%v snap=%d", parsed.Restored, parsed.Snap)
	}
	if !strings.Contains(parsed.Out, "Score: 15") || !strings.Contains(parsed.Out, "Score: 20") {
		t.Fatalf("unexpected game output: %s", parsed.Out)
	}
	// After loadit (restoring saved state at 15), re-describing _main prints "Room score: 15".
	if !strings.Contains(parsed.Out, "Room score: 15") {
		t.Fatalf("expected loaded room score 15, got:\n%s", parsed.Out)
	}
}

func TestProtocolPasswordAndChoicesCallbacks(t *testing.T) {
	dir := writeTestProject(t, map[string]string{
		"rooms/_main.if": "<# show_canvas 800 600 #>\n<# b #>Welcome<# /b #>!\n! login\n    > <password&pw>\n    PW: &pw\n! menu\n    % true\n        > Pick:\n          0 Alpha\n            Picked alpha\n            : break\n          0 Beta\n            Picked beta\n            : continue\n",
	})
	res, err := Compile(CompileOptions{GameDir: dir})
	if err != nil {
		t.Fatal(err)
	}

	workDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(workDir, "game.js"), []byte(res.JSSource), 0644); err != nil {
		t.Fatal(err)
	}

	script := `const IFGame = require('./game.js');
var richOut = '';
var seenChoices = null;
var cleared = 0;
var g1 = IFGame.create({
    stripProtocol: false,
    onOutput: function (s) { richOut += s; },
    onChoices: function (opts) { seenChoices = opts; },
    onClearChoices: function () { cleared++; }
});
g1.start();
g1.sendInput('login');
var waitKind = g1.isWaiting();
g1.sendInput('secret123');
g1.sendInput('menu');
g1.sendInput('2');
g1.sendInput('1');

var plainOut = '';
var g2 = IFGame.create({
    stripProtocol: true,
    onOutput: function (s) { plainOut += s; }
});
g2.start();
g2.sendInput('login');
g2.sendInput('secret123');

process.stdout.write(JSON.stringify({
    richOut: richOut,
    plainOut: plainOut,
    seenChoices: seenChoices,
    cleared: cleared,
    waitKind: waitKind
}));
`
	out := runNodeScript(t, workDir, script)
	var parsed struct {
		RichOut     string              `json:"richOut"`
		PlainOut    string              `json:"plainOut"`
		SeenChoices []map[string]string `json:"seenChoices"`
		Cleared     int                 `json:"cleared"`
		WaitKind    string              `json:"waitKind"`
	}
	if err := json.Unmarshal([]byte(out), &parsed); err != nil {
		t.Fatalf("unmarshal: %v (%s)", err, out)
	}
	if !strings.Contains(parsed.RichOut, "<# show_canvas 800 600 #>") ||
		!strings.Contains(parsed.RichOut, "<# b #>Welcome<# /b #>!") ||
		!strings.Contains(parsed.RichOut, "<# password_mode #>") {
		t.Fatalf("expected protocol tags in rich output, got:\n%s", parsed.RichOut)
	}
	if parsed.WaitKind != "input_password" || !strings.Contains(parsed.RichOut, "PW: secret123") {
		t.Fatalf("expected password input flow, waitKind=%q out=%s", parsed.WaitKind, parsed.RichOut)
	}
	if strings.Contains(parsed.PlainOut, "<#") || !strings.Contains(parsed.PlainOut, "Welcome!") {
		t.Fatalf("expected protocol stripped in plain mode, got:\n%s", parsed.PlainOut)
	}
	if len(parsed.SeenChoices) != 2 || parsed.SeenChoices[0]["key"] != "1" || parsed.Cleared != 2 {
		t.Fatalf("unexpected choice callback state: cleared=%d choices=%#v", parsed.Cleared, parsed.SeenChoices)
	}
	if !strings.Contains(parsed.RichOut, "Picked beta") || !strings.Contains(parsed.RichOut, "Picked alpha") {
		t.Fatalf("expected loop+choice continue/break output, got:\n%s", parsed.RichOut)
	}
}

func TestProtocolTagVariablesInterpolate(t *testing.T) {
	dir := writeTestProject(t, map[string]string{
		"variables.if":   "$ cash 500\n$ day 3\n$ city \"aldenmark\"\n",
		"rooms/_main.if": "<# state $cash $day $city #>\nvisible\n",
	})
	res, err := Compile(CompileOptions{GameDir: dir})
	if err != nil {
		t.Fatal(err)
	}

	workDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(workDir, "game.js"), []byte(res.JSSource), 0644); err != nil {
		t.Fatal(err)
	}
	script := `const IFGame = require('./game.js');
var rich = '';
var g1 = IFGame.create({stripProtocol: false, onOutput: function (s) { rich += s; }});
g1.start();
var plain = '';
var g2 = IFGame.create({stripProtocol: true, onOutput: function (s) { plain += s; }});
g2.start();
process.stdout.write(JSON.stringify({rich: rich, plain: plain}));
`
	out := runNodeScript(t, workDir, script)
	var parsed struct {
		Rich  string `json:"rich"`
		Plain string `json:"plain"`
	}
	if err := json.Unmarshal([]byte(out), &parsed); err != nil {
		t.Fatalf("unmarshal: %v (%s)", err, out)
	}
	if !strings.Contains(parsed.Rich, "<# state 500 3 aldenmark #>") {
		t.Fatalf("expected variables expanded inside protocol tag, got:\n%s", parsed.Rich)
	}
	if strings.Contains(parsed.Plain, "<#") || !strings.Contains(parsed.Plain, "visible") {
		t.Fatalf("expected protocol stripped in plain mode, got:\n%s", parsed.Plain)
	}
}

func TestEmptyCallbackBodyStartsCleanly(t *testing.T) {
	dir := writeTestProject(t, map[string]string{
		"rooms/_main.if":         "Start room.\n",
		"words/_before_input.if": "^ _before_input\n    ' comment-only callback body\n",
	})
	res, err := Compile(CompileOptions{GameDir: dir})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(res.JSSource, `"_before_input":null`) {
		t.Fatalf("empty callback body must not serialize as null")
	}
	if !strings.Contains(res.JSSource, `"callbacks":{"_before_input":`) {
		t.Fatalf("expected _before_input callback in generated data")
	}

	workDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(workDir, "game.js"), []byte(res.JSSource), 0644); err != nil {
		t.Fatal(err)
	}
	script := `const IFGame = require('./game.js');
var out = '';
var g = IFGame.create({
    stripProtocol: true,
    onOutput: function (s) { out += s; }
});
g.start();
process.stdout.write(JSON.stringify({ out: out, waiting: g.isWaiting() }));
`
	out := runNodeScript(t, workDir, script)
	var parsed struct {
		Out     string `json:"out"`
		Waiting string `json:"waiting"`
	}
	if err := json.Unmarshal([]byte(out), &parsed); err != nil {
		t.Fatalf("unmarshal: %v (%s)", err, out)
	}
	if !strings.Contains(parsed.Out, "Start room.") || parsed.Waiting != "cmd" {
		t.Fatalf("unexpected start result: %+v", parsed)
	}
}

func TestInventoryPrintDisplayNameSpaces(t *testing.T) {
	dir := writeTestProject(t, map[string]string{
		"rooms/_main.if": "Start room.\n! inv\n    : player_inventory_print\n! quit\n    : quit\n@ brass_lamp\n    ! take\n        : player_take @brass_lamp\n        Took lamp.\n",
	})
	res, err := Compile(CompileOptions{GameDir: dir})
	if err != nil {
		t.Fatal(err)
	}

	workDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(workDir, "game.js"), []byte(res.JSSource), 0644); err != nil {
		t.Fatal(err)
	}
	script := `const IFGame = require('./game.js');
var out = '';
var g = IFGame.create({
    stripProtocol: true,
    onOutput: function (s) { out += s; }
});
g.start();
g.sendInput('take brass lamp');
g.sendInput('inv');
process.stdout.write(JSON.stringify({ out: out }));
`
	nodeOut := runNodeScript(t, workDir, script)
	var parsed struct {
		Out string `json:"out"`
	}
	if err := json.Unmarshal([]byte(nodeOut), &parsed); err != nil {
		t.Fatalf("unmarshal: %v (%s)", err, nodeOut)
	}
	if !strings.Contains(parsed.Out, "brass lamp") || strings.Contains(parsed.Out, "brass_lamp") {
		t.Fatalf("inventory should display 'brass lamp' with a space, got:\n%s", parsed.Out)
	}
}

func TestHTMLGenerationAndScriptTagEscaping(t *testing.T) {
	dir := writeTestProject(t, map[string]string{
		"rooms/_main.if": "Watch out for </script> tags!\n",
	})
	workDir := t.TempDir()
	jsPath := filepath.Join(workDir, "sub", "mygame.js")
	linkedHTML := filepath.Join(workDir, "linked.html")
	bundledHTML := filepath.Join(workDir, "bundled.html")

	resLinked, err := Compile(CompileOptions{
		GameDir:    dir,
		OutputPath: jsPath,
		HTMLPath:   linkedHTML,
		BundleHTML: false,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(resLinked.HTMLSource, `<script src="sub/mygame.js"></script>`) {
		t.Fatalf("expected linked script tag, got:\n%s", resLinked.HTMLSource)
	}
	if !strings.Contains(resLinked.HTMLSource, "window.IFShell") {
		t.Fatalf("expected unified IFShell embedded in linked HTML")
	}
	if !strings.Contains(resLinked.HTMLSource, `id="status-bar"`) {
		t.Fatalf("expected status bar element in linked HTML")
	}

	resBundled, err := Compile(CompileOptions{
		GameDir:    dir,
		OutputPath: jsPath,
		HTMLPath:   bundledHTML,
		BundleHTML: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(strings.ToLower(resBundled.HTMLSource), "</script> tags") {
		t.Fatalf("unescaped </script> leaked into bundled HTML")
	}
	if !strings.Contains(resBundled.HTMLSource, `\u003c/script\u003e tags!`) {
		t.Fatalf("expected JSON-escaped \\u003c/script\\u003e in bundled HTML")
	}
	if escaped := escapeInlineScript("</script></SCRIPT>"); escaped != `<\/script><\/script>` {
		t.Fatalf("unexpected escapeInlineScript result: %q", escaped)
	}
}

func TestShellCustomTagParsers(t *testing.T) {
	shellJS, err := web.ReadShellJS()
	if err != nil {
		t.Fatal(err)
	}
	workDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(workDir, "if.js"), []byte(shellJS), 0644); err != nil {
		t.Fatal(err)
	}

	script := `const fs = require('fs');
const vm = require('vm');
const assert = require('assert');

function makeClassList(el) {
    return {
        contains: function (c) { return el._classes.has(c); },
        add: function (c) { el._classes.add(c); },
        remove: function (c) { el._classes.delete(c); }
    };
}

function makeEl(tagName, id) {
    const el = {
        tagName: tagName.toUpperCase(),
        id: id || '',
        children: [],
        _classes: new Set(),
        style: {},
        value: '',
        type: 'text',
        placeholder: '',
        src: '',
        width: 1024,
        height: 1024,
        scrollHeight: 0,
        clientHeight: 0,
        scrollTop: 0,
        paused: false,
        played: 0,
        _ctxOps: [],
        addEventListener: function () {},
        focus: function () {},
        appendChild: function (child) {
            this.children.push(child);
            return child;
        },
        get textContent() {
            return this.children.map(c => (c.nodeType === 3 ? c.data : c.textContent)).join('');
        },
        set innerHTML(v) {
            if (v === '') this.children = [];
        },
        getContext: function () {
            const self = this;
            return {
                clearRect: function (x, y, w, h) { self._ctxOps.push(['clearRect', x, y, w, h]); },
                fillRect: function (x, y, w, h) { self._ctxOps.push(['fillRect', x, y, w, h, this.fillStyle]); },
                drawImage: function (img, x, y) { self._ctxOps.push(['drawImage', img.src, x, y]); }
            };
        },
        play: function () { this.played++; return Promise.resolve(); },
        pause: function () { this.paused = true; }
    };
    el.classList = makeClassList(el);
    return el;
}

const outputEl = makeEl('div', 'output');
const statusEl = makeEl('div', 'status-bar');
statusEl._classes.add('hidden');
const inputEl = makeEl('input', 'input');
const formEl = makeEl('form', 'form');
const choicesEl = makeEl('div', 'choices');
choicesEl._classes.add('hidden');
const canvasContainerEl = makeEl('div', 'canvas-container');
canvasContainerEl._classes.add('hidden');
const canvasEl = makeEl('canvas', 'main-canvas');
const musicEl = makeEl('audio', 'music-player');
const soundEl = makeEl('audio', 'sound-player');

const byId = {
    output: outputEl,
    'status-bar': statusEl,
    input: inputEl,
    form: formEl,
    choices: choicesEl,
    'canvas-container': canvasContainerEl,
    'main-canvas': canvasEl,
    'music-player': musicEl,
    'sound-player': soundEl
};

const windowObj = {
    IF_MANUAL_BOOT: true,
    scrollTo: function () {}
};
const sandbox = {
    window: windowObj,
    document: {
        body: { scrollHeight: 100 },
        getElementById: function (id) { return byId[id] || null; },
        createTextNode: function (data) { return { nodeType: 3, data: String(data) }; },
        createElement: function (tag) { return makeEl(tag); },
        addEventListener: function () {}
    },
    Image: function () {
        const img = { src: '', onload: null, onerror: null };
        setTimeout(function () { if (img.onload) img.onload(); }, 0);
        return img;
    },
    sessionStorage: {
        getItem: function () { return null; },
        setItem: function () {},
        removeItem: function () {}
    }
};
windowObj.document = sandbox.document;
vm.createContext(sandbox);
vm.runInContext(fs.readFileSync('if.js', 'utf8'), sandbox);

let uiRef = null;
const sent = [];
const driver = {
    start: function (ui) { uiRef = ui; ui.onReady(); },
    sendInput: function (v) { sent.push(v); }
};
const IFShell = sandbox.window.IFShell;
IFShell.mount(driver);

// 1. Default shell has NO built-in <# b #> support (strips unrecognized tags cleanly)
uiRef.onOutput('<# b #>Plain<# /b #>!\n');
assert.strictEqual(outputEl.textContent, 'Plain!\n');
assert.strictEqual(outputEl.children.some(c => c.tagName === 'STRONG'), false);

// 2. Registering custom inline tags via registerTag + pushElement/popElement
IFShell.registerTag('B', function (ctx) {
    ctx.pushElement(sandbox.document.createElement('strong'));
});
IFShell.registerTag('/B', function (ctx) {
    ctx.popElement('strong');
});
uiRef.onOutput('<# b #>Bold<# /b #>!\n');
const strongNode = outputEl.children.find(c => c.tagName === 'STRONG');
assert.ok(strongNode, 'expected <strong> created by registered B tag');
assert.strictEqual(strongNode.textContent, 'Bold');

// 3. Generic registerTagParser intercepts custom tags and can fall through
const seenAlerts = [];
const unreg = IFShell.registerTagParser(function (ctx) {
    if (ctx.name === 'ALERT') {
        seenAlerts.push(ctx.argText);
        ctx.appendText('[' + ctx.argText.toUpperCase() + ']');
        return true;
    }
    return false;
});
uiRef.onOutput('<# alert watch out #>\n');
assert.deepStrictEqual(seenAlerts, ['watch out']);
assert.ok(outputEl.textContent.includes('[WATCH OUT]'));
unreg();

// 4. Built-in IMAGE inline when canvas hidden, and canvas draw when SHOW_CANVAS is active
uiRef.onOutput('<# image pic1.png #>\n');
assert.ok(outputEl.children.some(c => c.tagName === 'IMG' && c.src === 'pic1.png'));

uiRef.onOutput('<# show_canvas 320 200 #>\n<# clear_canvas #000 #>\n<# image pic2.png 10 20 #>\n');
assert.strictEqual(canvasContainerEl.classList.contains('hidden'), false);
assert.strictEqual(canvasEl.width, 320);
assert.strictEqual(canvasEl.height, 200);
assert.ok(canvasEl._ctxOps.some(op => op[0] === 'fillRect' && op[5] === '#000'));

// 5. Built-in play_music, stop_music, play_sound, password_mode
uiRef.onOutput('<# play_music theme.mp3 #>\n<# play_sound ding.wav #>\n<# password_mode #>\n');
assert.strictEqual(musicEl.src, 'theme.mp3');
assert.strictEqual(musicEl.played, 1);
assert.strictEqual(soundEl.src, 'ding.wav');
assert.strictEqual(soundEl.played, 1);
assert.strictEqual(inputEl.type, 'password');
uiRef.onOutput('<# stop_music #>\n');
assert.strictEqual(musicEl.paused, true);

// 6. Presentation tags render flat styled spans; state persists across lines.
const beforeStyle = outputEl.children.length;
uiRef.onOutput('<# red #><# bold #>Alert<# /bold #> plain<# /red #>!\n');
const styleSpans = outputEl.children.slice(beforeStyle).filter(c => c.tagName === 'SPAN');
assert.ok(styleSpans.some(c => c.className.indexOf('if-fg-red') !== -1 && c.className.indexOf('if-bold') !== -1 && c.textContent === 'Alert'));
assert.ok(styleSpans.some(c => c.className.indexOf('if-fg-red') !== -1 && c.className.indexOf('if-bold') === -1 && c.textContent === ' plain'));
assert.ok(outputEl.textContent.indexOf('Alert plain!') !== -1);

const beforePersist = outputEl.children.length;
uiRef.onOutput('<# bg_blue #>Persist\n<# color_default #>host\n<# /bg_blue #>After\n');
const persistSpans = outputEl.children.slice(beforePersist).filter(c => c.tagName === 'SPAN');
assert.ok(persistSpans.some(c => c.className.indexOf('if-bg-blue') !== -1 && c.textContent === 'Persist'));
assert.ok(persistSpans.some(c => c.className.indexOf('if-bg-blue') !== -1 && c.textContent === 'host'));
assert.ok(outputEl.textContent.indexOf('Persist\nhost\nAfter\n') !== -1);

const beforeReset = outputEl.children.length;
uiRef.onOutput('<# red #>A<# style_reset #>B\n');
const resetSpans = outputEl.children.slice(beforeReset).filter(c => c.tagName === 'SPAN');
assert.ok(resetSpans.some(c => c.className.indexOf('if-fg-red') !== -1 && c.textContent === 'A'));
assert.ok(!resetSpans.some(c => c.className.indexOf('if-fg-red') !== -1 && c.textContent === 'B'));

// Legacy/pre wrapper tags are not built in.
uiRef.onOutput('<# pre #>plain<# /pre #>\n');
assert.ok(!outputEl.children.some(c => c.tagName === 'PRE'));

// Status bar updates via onStatus, renders style tags, stays out of transcript.
uiRef.onStatus('<# red #><# bold #>Room<# /bold #><# /red #>: Hall');
assert.strictEqual(statusEl.classList.contains('hidden'), false);
assert.strictEqual(statusEl.textContent, 'Room: Hall');
assert.ok(statusEl.children.some(c => c.tagName === 'SPAN' && c.className.indexOf('if-fg-red') !== -1 && c.className.indexOf('if-bold') !== -1 && c.textContent === 'Room'));
assert.ok(outputEl.textContent.indexOf('Room: Hall') === -1);
uiRef.onStatus('');
assert.strictEqual(statusEl.classList.contains('hidden'), true);

console.log('SHELL_TAGS_OK');
`
	out := runNodeScript(t, workDir, script)
	if strings.TrimSpace(out) != "SHELL_TAGS_OK" {
		t.Fatalf("unexpected output: %q", out)
	}
}

func TestJSGenSysInputCaseAndReadOnly(t *testing.T) {
	dir := writeTestProject(t, map[string]string{
		"config.if": "$ _prompt \"> \"\n$ _start_room \"#_main\"\n",
		"rooms/_main.if": `Init: $_input
! Go <word$dir>
    Raw: $_input
! trywrite
    : set $_input "hack"
    After: $_input
! quit
    : quit
`,
	})
	res, err := Compile(CompileOptions{GameDir: dir})
	if err != nil {
		t.Fatalf("Compile: %v", err)
	}
	workDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(workDir, "game.js"), []byte(res.JSSource), 0644); err != nil {
		t.Fatal(err)
	}
	script := `const IFGame = require('./game.js');
var out = '';
var g = IFGame.create({
    stripProtocol: true,
    onOutput: function (s) { out += s; }
});
g.start();
g.sendInput('  Go North  ');
g.sendInput('trywrite');
g.sendInput('quit');
process.stdout.write(out);
`
	out := runNodeScript(t, workDir, script)
	for _, want := range []string{"Raw: Go North", "ERROR: System variable is read-only.", "After: trywrite"} {
		if !strings.Contains(out, want) {
			t.Errorf("expected %q in output, got:\n%s", want, out)
		}
	}
}

func TestJSGenTimeMsHostNow(t *testing.T) {
	dir := writeTestProject(t, map[string]string{
		"config.if": "$ _prompt \"> \"\n$ _start_room \"#_main\"\n",
		"rooms/_main.if": `Clock room
! times
    : set &t0 time_ms
    : set &t1 time_ms
    T0: &t0 T1: &t1
! quit
    : quit
`,
	})
	res, err := Compile(CompileOptions{GameDir: dir})
	if err != nil {
		t.Fatalf("Compile: %v", err)
	}
	workDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(workDir, "game.js"), []byte(res.JSSource), 0644); err != nil {
		t.Fatal(err)
	}
	script := `const IFGame = require('./game.js');
var out = '';
var values = [1000, 1250];
var idx = 0;
var g = IFGame.create({
    stripProtocol: true,
    onOutput: function (s) { out += s; },
    now: function () { var v = values[idx % values.length]; idx++; return v; }
});
g.start();
g.sendInput('times');
g.sendInput('quit');
process.stdout.write(out);
`
	out := runNodeScript(t, workDir, script)
	if !strings.Contains(out, "T0: 0 T1: 250") {
		t.Fatalf("expected host.now-driven clock T0: 0 T1: 250, got:\n%s", out)
	}
}

func TestJSGenTargetFlags(t *testing.T) {
	dir := writeTestProject(t, map[string]string{
		"config.if": "$ _prompt \"> \"\n$ _start_room \"#_main\"\n",
		"rooms/_main.if": `Target room.
! flags
    GO= $_go JS= $_js C= $_c Z= $_z GLULX= $_glulx MUD= $_mud
! quit
    : quit
`,
	})
	res, err := Compile(CompileOptions{GameDir: dir})
	if err != nil {
		t.Fatalf("Compile: %v", err)
	}
	workDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(workDir, "game.js"), []byte(res.JSSource), 0644); err != nil {
		t.Fatal(err)
	}
	script := `const IFGame = require('./game.js');
var out = '';
var g = IFGame.create({
    stripProtocol: true,
    onOutput: function (s) { out += s; }
});
g.start();
g.sendInput('flags');
g.sendInput('quit');
process.stdout.write(out);
`
	out := runNodeScript(t, workDir, script)
	want := "GO= false JS= true C= false Z= false GLULX= false MUD= false"
	if !strings.Contains(out, want) {
		t.Fatalf("expected JS target flags %q, got:\n%s", want, out)
	}
}

func TestProtocolTagEmbeddedVariablesExpanded(t *testing.T) {
	dir := writeTestProject(t, map[string]string{
		"variables.if":   "$ cash 500\n$ day 3\n$ city \"aldenmark\"\n",
		"rooms/_main.if": "<# state $cash $day $city #>\nvisible\n",
	})
	res, err := Compile(CompileOptions{GameDir: dir})
	if err != nil {
		t.Fatalf("Compile: %v", err)
	}
	workDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(workDir, "game.js"), []byte(res.JSSource), 0644); err != nil {
		t.Fatal(err)
	}
	script := `const IFGame = require('./game.js');
var rich = '';
var plain = '';
var g = IFGame.create({
    stripProtocol: false,
    onOutput: function (s) { rich += s; }
});
g.start();
var p = IFGame.create({
    stripProtocol: true,
    onOutput: function (s) { plain += s; }
});
p.start();
process.stdout.write(JSON.stringify({ rich: rich, plain: plain }));
`
	out := runNodeScript(t, workDir, script)
	var parsed struct {
		Rich  string `json:"rich"`
		Plain string `json:"plain"`
	}
	if err := json.Unmarshal([]byte(out), &parsed); err != nil {
		t.Fatalf("unmarshal: %v (%s)", err, out)
	}
	if !strings.Contains(parsed.Rich, "<# state 500 3 aldenmark #>") {
		t.Fatalf("expected embedded variables expanded inside protocol tag, got %q", parsed.Rich)
	}
	if strings.Contains(parsed.Plain, "<#") || !strings.Contains(parsed.Plain, "visible") {
		t.Fatalf("expected protocol tags stripped in plain mode, got %q", parsed.Plain)
	}
}

func TestJSGenQuotedStringAfterOpenParenAndMissingMain(t *testing.T) {
	gameDir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(gameDir, "rooms"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(gameDir, "rooms", "other.if"), []byte("Other.\n"), 0644); err != nil {
		t.Fatal(err)
	}
	res, err := Compile(CompileOptions{GameDir: gameDir})
	if err != nil {
		t.Fatalf("Compile without _main.if failed: %v", err)
	}
	if res.JSSource == "" {
		t.Fatal("expected non-empty JS output")
	}

	gameDir2 := t.TempDir()
	if err := os.MkdirAll(filepath.Join(gameDir2, "rooms"), 0755); err != nil {
		t.Fatal(err)
	}
	src := ": print (\"hello world\")\n: print (\"a ' b\")\n: print (\"a ) b\")\n"
	if err := os.WriteFile(filepath.Join(gameDir2, "rooms", "_main.if"), []byte(src), 0644); err != nil {
		t.Fatal(err)
	}
	res2, err := Compile(CompileOptions{GameDir: gameDir2})
	if err != nil {
		t.Fatalf("Compile with quoted strings after '(' failed: %v", err)
	}
	workDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(workDir, "game.js"), []byte(res2.JSSource), 0644); err != nil {
		t.Fatal(err)
	}
	out := runNodeScript(t, workDir, `const IFGame = require('./game.js'); var s = ''; var g = IFGame.create({ onOutput: function (c) { s += c; } }); g.start(); process.stdout.write(s);`)
	if !strings.Contains(out, "hello world") || !strings.Contains(out, "a ' b") || !strings.Contains(out, "a ) b") {
		t.Fatalf("unexpected output from JS runtime: %q", out)
	}
}
