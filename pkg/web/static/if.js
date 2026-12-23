(function () {
    'use strict';

    // ES5-safe localStorage fallback for strict file:// browser profiles
    (function ensureLocalStorage() {
        try {
            var testKey = '__if_ls_test__';
            if (typeof window !== 'undefined' && window.localStorage) {
                window.localStorage.setItem(testKey, '1');
                window.localStorage.removeItem(testKey);
            }
        } catch (e) {
            try {
                var mem = {};
                Object.defineProperty(window, 'localStorage', {
                    configurable: true,
                    value: {
                        getItem: function (k) {
                            return Object.prototype.hasOwnProperty.call(mem, k) ? mem[k] : null;
                        },
                        setItem: function (k, v) {
                            mem[k] = String(v);
                        },
                        removeItem: function (k) {
                            delete mem[k];
                        },
                        key: function (i) {
                            var keys = Object.keys(mem);
                            return (i >= 0 && i < keys.length) ? keys[i] : null;
                        },
                        get length() {
                            return Object.keys(mem).length;
                        }
                    }
                });
            } catch (e2) { }
        }
    })();

    var globalTags = {};
    var globalTagParsers = [];

    function trimStr(s) {
        return String(s).replace(/^\s+|\s+$/g, '');
    }

    function hasClass(el, cls) {
        if (!el) return false;
        if (el.classList) return el.classList.contains(cls);
        return (' ' + (el.className || '') + ' ').indexOf(' ' + cls + ' ') !== -1;
    }

    function addClass(el, cls) {
        if (!el) return;
        if (el.classList) {
            el.classList.add(cls);
        } else if (!hasClass(el, cls)) {
            el.className = el.className ? (el.className + ' ' + cls) : cls;
        }
    }

    function removeClass(el, cls) {
        if (!el) return;
        if (el.classList) {
            el.classList.remove(cls);
        } else {
            el.className = trimStr((' ' + (el.className || '') + ' ').replace(' ' + cls + ' ', ' '));
        }
    }

    var builtinTags = {
        SHOW_CANVAS: function (ctx) {
            var el = ctx.elements;
            removeClass(el.canvasContainer, 'hidden');
            if (el.canvas) {
                if (ctx.args.length >= 2) {
                    var w = parseInt(ctx.args[0], 10);
                    var h = parseInt(ctx.args[1], 10);
                    if (!isNaN(w) && !isNaN(h)) {
                        if (el.canvas.width !== w) el.canvas.width = w;
                        if (el.canvas.height !== h) el.canvas.height = h;
                    }
                } else {
                    if (el.canvas.width !== 1024) el.canvas.width = 1024;
                    if (el.canvas.height !== 1024) el.canvas.height = 1024;
                }
            }
        },
        HIDE_CANVAS: function (ctx) {
            addClass(ctx.elements.canvasContainer, 'hidden');
        },
        CLEAR_CANVAS: function (ctx) {
            var el = ctx.elements;
            if (el.canvasCtx && el.canvas) {
                el.canvasCtx.clearRect(0, 0, el.canvas.width, el.canvas.height);
                if (ctx.args.length >= 1) {
                    el.canvasCtx.fillStyle = ctx.args[0];
                    el.canvasCtx.fillRect(0, 0, el.canvas.width, el.canvas.height);
                }
            }
        },
        IMAGE: function (ctx) {
            if (ctx.args.length < 1) return;
            var el = ctx.elements;
            var imgPath = ctx.args[0].replace(/['"]+/g, '');
            if (el.canvasContainer && !hasClass(el.canvasContainer, 'hidden') && el.canvasCtx) {
                var x = 0;
                var y = 0;
                if (ctx.args.length >= 3) {
                    x = parseInt(ctx.args[1], 10) || 0;
                    y = parseInt(ctx.args[2], 10) || 0;
                }
                var canvasImg = new Image();
                canvasImg.onload = function () {
                    el.canvasCtx.drawImage(canvasImg, x, y);
                };
                canvasImg.onerror = function () { };
                canvasImg.src = imgPath;
            } else {
                var inlineImg = document.createElement('img');
                inlineImg.src = imgPath;
                inlineImg.alt = '';
                if (typeof inlineImg.addEventListener === 'function') {
                    inlineImg.addEventListener('load', ctx.scrollToBottom);
                }
                ctx.appendNode(inlineImg);
            }
        },
        PLAY_MUSIC: function (ctx) {
            if (ctx.args.length < 1) return;
            var musicPath = ctx.args[0].replace(/['"]+/g, '');
            var audio = ctx.elements.musicPlayer;
            if (audio && (!audio.src || audio.src.slice(-musicPath.length) !== musicPath)) {
                audio.src = musicPath;
                if (typeof audio.play === 'function') {
                    var p = audio.play();
                    if (p && typeof p.catch === 'function') {
                        p.catch(function () { });
                    }
                }
            }
        },
        STOP_MUSIC: function (ctx) {
            var audio = ctx.elements.musicPlayer;
            if (audio) {
                if (typeof audio.pause === 'function') {
                    audio.pause();
                }
                audio.currentTime = 0;
            }
        },
        PLAY_SOUND: function (ctx) {
            if (ctx.args.length < 1) return;
            var soundPath = ctx.args[0].replace(/['"]+/g, '');
            var audio = ctx.elements.soundPlayer;
            if (audio) {
                audio.src = soundPath;
                if (typeof audio.play === 'function') {
                    var p = audio.play();
                    if (p && typeof p.catch === 'function') {
                        p.catch(function () { });
                    }
                }
            }
        },
        PASSWORD_MODE: function (ctx) {
            var inp = ctx.elements.input;
            if (inp) {
                inp.type = 'password';
                inp.placeholder = 'Password...';
            }
        }
    };

    // Presentation command registry (mirrors if-lang/pkg/tagreg).
    var STYLE_COLORS = {
        'black': true, 'red': true, 'green': true, 'yellow': true,
        'blue': true, 'magenta': true, 'cyan': true, 'white': true,
        'lightgray': true, 'mediumgray': true, 'darkgray': true
    };
    var STYLE_ATTRS = {
        'bold': true, 'italic': true, 'reverse': true, 'fixed': true
    };

    function parseStyleCommand(content) {
        var s = trimStr(String(content || '')).toLowerCase();
        if (!s) return null;
        var close = false;
        if (s.charAt(0) === '/') {
            close = true;
            s = trimStr(s.slice(1));
        }
        if (s === 'style_reset') {
            if (close) return null;
            return { kind: 'reset', close: false };
        }
        if (s === 'color_default') {
            return { kind: 'fg', color: 'default', close: close };
        }
        if (s === 'bg_default') {
            return { kind: 'bg', color: 'default', close: close };
        }
        if (STYLE_COLORS[s]) {
            return { kind: 'fg', color: s, close: close };
        }
        if (s.length > 3 && s.slice(0, 3) === 'bg_' && STYLE_COLORS[s.slice(3)]) {
            return { kind: 'bg', color: s.slice(3), close: close };
        }
        if (STYLE_ATTRS[s]) {
            return { kind: 'attr', attr: s, close: close };
        }
        return null;
    }

    function createServerDriver() {
        function xhrJson(method, url, body, cb) {
            var xhr = new XMLHttpRequest();
            xhr.open(method, url, true);
            if (body !== null) {
                xhr.setRequestHeader('Content-Type', 'application/json');
            }
            xhr.onreadystatechange = function () {
                if (xhr.readyState !== 4) {
                    return;
                }
                if (xhr.status >= 200 && xhr.status < 300) {
                    var parsed = null;
                    if (xhr.responseText) {
                        try {
                            parsed = JSON.parse(xhr.responseText);
                        } catch (e) {
                            parsed = null;
                        }
                    }
                    cb(null, parsed);
                } else {
                    cb(new Error('HTTP ' + xhr.status), null);
                }
            };
            xhr.onerror = function () {
                cb(new Error('Network error'), null);
            };
            xhr.send(body);
        }

        return {
            start: function (ui) {
                var currentChoicesJson = '';
                ui.onReady();

                function poll() {
                    xhrJson('GET', '/api/output', null, function (errOut, parts) {
                        if (!errOut && parts && parts.length > 0) {
                            ui.onOutput(parts.join(''));
                        }
                        xhrJson('GET', '/api/choices', null, function (errCh, choices) {
                            if (!errCh) {
                                var list = choices || [];
                                var choicesStr = JSON.stringify(list);
                                if (choicesStr !== currentChoicesJson) {
                                    currentChoicesJson = choicesStr;
                                    if (list.length > 0) {
                                        ui.onChoices(list);
                                    } else {
                                        ui.onClearChoices();
                                    }
                                }
                            }
                            setTimeout(poll, 200);
                        });
                    });
                }

                poll();
            },
            sendInput: function (val) {
                xhrJson('POST', '/api/input', JSON.stringify({ input: val }), function () { });
            }
        };
    }

    function decodeBase64Bytes(b64) {
        var bin = atob(b64);
        var bytes = new Uint8Array(bin.length);
        for (var i = 0; i < bin.length; i++) {
            bytes[i] = bin.charCodeAt(i);
        }
        return bytes;
    }

    function loadWasmBase64Script() {
        return new Promise(function (resolve, reject) {
            if (typeof window.IF_WASM_B64 === 'string') {
                resolve(window.IF_WASM_B64);
                return;
            }
            var script = document.createElement('script');
            script.src = 'if-wasm.b64.js';
            script.onload = function () {
                if (typeof window.IF_WASM_B64 === 'string') {
                    resolve(window.IF_WASM_B64);
                } else {
                    reject(new Error('if-wasm.b64.js did not provide embedded WASM data'));
                }
            };
            script.onerror = function () {
                reject(new Error('Failed to load if-wasm.b64.js'));
            };
            document.head.appendChild(script);
        });
    }

    function createWasmDriver(wasmUrl) {
        var url = wasmUrl || 'if-wasm.wasm';
        return {
            start: function (ui) {
                var go = new Go();
                function instantiateFromFetch() {
                    if (typeof WebAssembly.instantiateStreaming === 'function') {
                        return WebAssembly.instantiateStreaming(fetch(url), go.importObject).catch(function () {
                            return fetch(url).then(function (res) {
                                if (!res.ok) {
                                    throw new Error('HTTP ' + res.status);
                                }
                                return res.arrayBuffer();
                            }).then(function (buf) {
                                return WebAssembly.instantiate(buf, go.importObject);
                            });
                        });
                    }
                    return fetch(url).then(function (res) {
                        if (!res.ok) {
                            throw new Error('HTTP ' + res.status);
                        }
                        return res.arrayBuffer();
                    }).then(function (buf) {
                        return WebAssembly.instantiate(buf, go.importObject);
                    });
                }
                function instantiateFromBase64() {
                    return loadWasmBase64Script().then(function (b64) {
                        var bytes = decodeBase64Bytes(b64);
                        window.IF_WASM_B64 = null;
                        return WebAssembly.instantiate(bytes, go.importObject);
                    });
                }
                var isFile = window.location && window.location.protocol === 'file:';
                var instantiatePromise = (isFile ? instantiateFromBase64() : instantiateFromFetch()).catch(function (err) {
                    if (isFile) {
                        throw err;
                    }
                    return instantiateFromBase64().catch(function () {
                        throw err;
                    });
                });
                instantiatePromise.then(function (result) {
                    go.run(result.instance);
                    wasmInit(ui.onOutput, ui.onChoices, ui.onClearChoices);
                    ui.onReady();
                }, function (err) {
                    ui.onReady();
                    ui.onOutput('Error loading WebAssembly: ' + err + '\n');
                });
            },
            sendInput: function (val) {
                if (typeof wasmSendInput === 'function') {
                    wasmSendInput(val);
                }
            }
        };
    }

    function shortHash(str) {
        var h = 2166136261;
        for (var i = 0; i < str.length; i++) {
            h ^= str.charCodeAt(i);
            h = (h * 16777619) >>> 0;
        }
        var hex = h.toString(16);
        while (hex.length < 8) {
            hex = '0' + hex;
        }
        return hex;
    }

    function clearSessionStorage(gameId) {
        if (!gameId) {
            return;
        }
        if (typeof window !== 'undefined' && typeof window.IF_CLEAR_SESSION_STORAGE === 'function') {
            try {
                window.IF_CLEAR_SESSION_STORAGE(gameId);
                return;
            } catch (e) { }
        }
        try {
            var prefix = 'if:' + gameId + ':';
            for (var i = sessionStorage.length - 1; i >= 0; i--) {
                var key = sessionStorage.key(i);
                if (key && key.indexOf(prefix) === 0) {
                    sessionStorage.removeItem(key);
                }
            }
        } catch (e) { }
    }

    function createJsDriver(gameFactory, opts) {
        var options = opts || {};
        var game = null;
        var gameId = (gameFactory && gameFactory.meta && gameFactory.meta.id) ? gameFactory.meta.id : 'default';
        var prefix = 'if:' + gameId + ':js:';
        var memFallback = {};

        var defaultStorage = {
            save: function (slot, data) {
                try {
                    if (typeof window !== 'undefined' && window.localStorage) {
                        window.localStorage.setItem(prefix + slot, data);
                        return true;
                    }
                } catch (e) { }
                memFallback[slot] = data;
                return true;
            },
            load: function (slot) {
                try {
                    if (typeof window !== 'undefined' && window.localStorage) {
                        var val = window.localStorage.getItem(prefix + slot);
                        if (val !== null) {
                            return val;
                        }
                    }
                } catch (e) { }
                return Object.prototype.hasOwnProperty.call(memFallback, slot) ? memFallback[slot] : null;
            }
        };

        return {
            start: function (ui) {
                game = gameFactory.create({
                    onOutput: ui.onOutput,
                    onChoices: ui.onChoices,
                    onClearChoices: ui.onClearChoices,
                    onStatus: ui.onStatus,
                    storage: options.storage || defaultStorage,
                    stripProtocol: false
                });
                ui.onReady();
                game.start();
            },
            sendInput: function (val) {
                if (game) {
                    game.sendInput(val);
                }
            }
        };
    }

    function registerTag(name, handler) {
        var key = trimStr(name).toUpperCase();
        if (key && typeof handler === 'function') {
            globalTags[key] = handler;
        }
        return IFShell;
    }

    function unregisterTag(name) {
        var key = trimStr(name).toUpperCase();
        if (key && Object.prototype.hasOwnProperty.call(globalTags, key)) {
            delete globalTags[key];
        }
        return IFShell;
    }

    function registerTagParser(parserFn) {
        if (typeof parserFn !== 'function') {
            return function () { };
        }
        globalTagParsers.push(parserFn);
        return function () {
            for (var i = globalTagParsers.length - 1; i >= 0; i--) {
                if (globalTagParsers[i] === parserFn) {
                    globalTagParsers.splice(i, 1);
                    break;
                }
            }
        };
    }

    function mount(driver, options) {
        var opts = options || {};
        var output = document.getElementById('output');
        var input = document.getElementById('input');
        if (!output || !input) {
            return;
        }

        // Only server-driven sessions (whose engine state survives a page
        // reload) should persist transcript/choices in sessionStorage. Fresh
        // WASM/JS sessions always start a new game, and keys must be scoped to
        // the game's $ _id so demos sharing an origin cannot leak into each
        // other.
        var persistSession = opts.persistSession !== false;
        var resolvedGameId = opts.gameId || '';
        if (!resolvedGameId && typeof window !== 'undefined') {
            if (window.IFGame && window.IFGame.meta && window.IFGame.meta.id) {
                resolvedGameId = window.IFGame.meta.id;
            } else if (window.IF_GAME_ID) {
                resolvedGameId = window.IF_GAME_ID;
            }
        }
        if (!resolvedGameId) {
            var pathSeed = (typeof location !== 'undefined' && location.pathname) ? location.pathname : 'default';
            resolvedGameId = shortHash(pathSeed);
        }
        if (typeof window !== 'undefined' && !window.IF_GAME_ID) {
            window.IF_GAME_ID = resolvedGameId;
        }
        var pageKey = 'if:' + resolvedGameId + ':session:';
        var transcriptKey = pageKey + 'transcript';
        var choicesKey = pageKey + 'choices';
        if (!persistSession) {
            clearSessionStorage(resolvedGameId);
        }

        var choiceContainer = document.getElementById('choices') || document.getElementById('choice-container');
        var formElement = document.getElementById('form');
        var loading = document.getElementById('loading');
        var gameContainer = document.getElementById('game-container');
        var canvasContainer = document.getElementById('canvas-container');
        var statusBar = document.getElementById('status-bar');
        var canvas = document.getElementById('main-canvas');
        var ctx2d = (canvas && typeof canvas.getContext === 'function') ? canvas.getContext('2d') : null;
        var musicPlayer = document.getElementById('music-player');
        var soundPlayer = document.getElementById('sound-player');

        var instTags = {};
        if (opts.tags) {
            for (var tk in opts.tags) {
                if (Object.prototype.hasOwnProperty.call(opts.tags, tk) && typeof opts.tags[tk] === 'function') {
                    instTags[trimStr(tk).toUpperCase()] = opts.tags[tk];
                }
            }
        }
        var instParsers = (opts.tagParsers && opts.tagParsers.length) ? opts.tagParsers.slice() : [];

        var elementStack = [];
        // Active presentation state: persistent across lines/turns until closed
        // or <#style_reset#>. Text is rendered as flat spans carrying the state
        // snapshot at append time, so no styled DOM element spans turns.
        function createStyleTracker() {
            return {
                state: { fg: 'default', bg: 'default', bold: false, italic: false, reverse: false, fixed: false },
                stacks: { fg: [], bg: [], bold: [], italic: [], reverse: [], fixed: [] }
            };
        }

        var outputStyle = createStyleTracker();

        function resetStyleTracker(tracker) {
            tracker.state = { fg: 'default', bg: 'default', bold: false, italic: false, reverse: false, fixed: false };
            tracker.stacks = { fg: [], bg: [], bold: [], italic: [], reverse: [], fixed: [] };
        }

        function applyStyleCommandTo(tracker, cmd) {
            if (!cmd) return;
            if (cmd.kind === 'reset') {
                resetStyleTracker(tracker);
                return;
            }
            if (cmd.kind === 'fg' || cmd.kind === 'bg') {
                var ch = cmd.kind;
                if (cmd.close) {
                    if (tracker.stacks[ch].length > 0) {
                        tracker.state[ch] = tracker.stacks[ch].pop();
                    }
                    return;
                }
                tracker.stacks[ch].push(tracker.state[ch]);
                tracker.state[ch] = cmd.color;
                return;
            }
            if (cmd.kind === 'attr') {
                var a = cmd.attr;
                if (cmd.close) {
                    if (tracker.stacks[a].length > 0) {
                        tracker.state[a] = tracker.stacks[a].pop();
                    }
                    return;
                }
                tracker.stacks[a].push(tracker.state[a]);
                tracker.state[a] = true;
            }
        }

        function styleTrackerClass(tracker) {
            var s = tracker.state;
            var classes = [];
            if (s.fg !== 'default') classes.push('if-fg-' + s.fg);
            if (s.bg !== 'default') classes.push('if-bg-' + s.bg);
            if (s.bold) classes.push('if-bold');
            if (s.italic) classes.push('if-italic');
            if (s.reverse) classes.push('if-reverse');
            if (s.fixed) classes.push('if-fixed');
            return classes.join(' ');
        }

        function resetStyleState() {
            resetStyleTracker(outputStyle);
        }

        function applyStyleCommand(cmd) {
            applyStyleCommandTo(outputStyle, cmd);
        }

        function currentStyleClass() {
            return styleTrackerClass(outputStyle);
        }

        function scrollToBottom() {
            if (output.scrollHeight > output.clientHeight && output.clientHeight > 0) {
                output.scrollTop = output.scrollHeight;
                return;
            }
            var overflowY = '';
            try {
                overflowY = window.getComputedStyle(output).overflowY;
            } catch (e) { }
            if (output.clientHeight > 0 && (overflowY === 'auto' || overflowY === 'scroll')) {
                output.scrollTop = output.scrollHeight;
                return;
            }
            if (typeof window !== 'undefined' && typeof window.scrollTo === 'function' && document.body) {
                window.scrollTo(0, document.body.scrollHeight);
            }
        }

        function saveTranscript() {
            if (!persistSession) {
                return;
            }
            try {
                sessionStorage.setItem(transcriptKey, output.textContent);
            } catch (e) { }
        }

        function currentTarget() {
            return elementStack.length > 0 ? elementStack[elementStack.length - 1] : output;
        }

        function appendText(text) {
            if (!text) return;
            var cls = currentStyleClass();
            if (cls) {
                var span = document.createElement('span');
                span.className = cls;
                span.appendChild(document.createTextNode(text));
                currentTarget().appendChild(span);
            } else {
                currentTarget().appendChild(document.createTextNode(text));
            }
            saveTranscript();
            scrollToBottom();
        }

        function appendNode(node) {
            if (!node) return;
            currentTarget().appendChild(node);
            saveTranscript();
            scrollToBottom();
        }

        function pushElement(el) {
            if (!el) return;
            currentTarget().appendChild(el);
            elementStack.push(el);
        }

        function popElement(tagName) {
            if (elementStack.length === 0) return;
            if (!tagName) {
                elementStack.pop();
                return;
            }
            var targetTag = String(tagName).toUpperCase();
            for (var i = elementStack.length - 1; i >= 0; i--) {
                var el = elementStack[i];
                if (el && el.tagName && String(el.tagName).toUpperCase() === targetTag) {
                    elementStack.length = i;
                    return;
                }
            }
            elementStack.pop();
        }

        var elementsMap = {
            output: output,
            statusBar: statusBar,
            input: input,
            form: formElement,
            choices: choiceContainer,
            canvasContainer: canvasContainer,
            canvas: canvas,
            canvasCtx: ctx2d,
            musicPlayer: musicPlayer,
            soundPlayer: soundPlayer
        };

        function parseTag(rawTag, isInline) {
            var content = trimStr(rawTag.slice(2, -2));
            if (!content) {
                return;
            }
            var m = /^(\S+)(?:\s+([\s\S]*))?$/.exec(content);
            var name = m ? m[1].toUpperCase() : content.toUpperCase();
            var argText = (m && m[2]) ? trimStr(m[2]) : '';
            var args = argText ? argText.split(/\s+/) : [];

            var ctx = {
                raw: rawTag,
                content: content,
                name: name,
                args: args,
                argText: argText,
                inline: !!isInline,
                appendText: appendText,
                appendNode: appendNode,
                pushElement: pushElement,
                popElement: popElement,
                scrollToBottom: scrollToBottom,
                sendInput: function (val) {
                    driver.sendInput(val);
                },
                elements: elementsMap
            };

            var i;
            for (i = 0; i < instParsers.length; i++) {
                if (instParsers[i](ctx) === true) {
                    return;
                }
            }
            for (i = 0; i < globalTagParsers.length; i++) {
                if (globalTagParsers[i](ctx) === true) {
                    return;
                }
            }
            if (Object.prototype.hasOwnProperty.call(instTags, name)) {
                instTags[name](ctx);
                return;
            }
            if (Object.prototype.hasOwnProperty.call(globalTags, name)) {
                globalTags[name](ctx);
                return;
            }
            var styleCmd = parseStyleCommand(content);
            if (styleCmd) {
                applyStyleCommand(styleCmd);
                return;
            }
            if (Object.prototype.hasOwnProperty.call(builtinTags, name)) {
                builtinTags[name](ctx);
            }
        }

        function appendFormattedChunk(line, addNewline) {
            var tagRe = /<#([\s\S]*?)#>/g;
            var lastIdx = 0;
            var match;
            while ((match = tagRe.exec(line)) !== null) {
                if (match.index > lastIdx) {
                    appendText(line.slice(lastIdx, match.index));
                }
                parseTag(match[0], true);
                lastIdx = tagRe.lastIndex;
            }
            if (lastIdx < line.length) {
                appendText(line.slice(lastIdx));
            }
            if (addNewline) {
                elementStack = [];
                appendText('\n');
            }
        }

        function clearChoices() {
            if (choiceContainer) {
                choiceContainer.innerHTML = '';
                addClass(choiceContainer, 'hidden');
            }
            if (formElement) {
                removeClass(formElement, 'hidden');
                var active = document.activeElement;
                var focusIsInGame = !active || active === document.body || !gameContainer || gameContainer.contains(active);
                if (input && typeof input.focus === 'function' && focusIsInGame) {
                    input.focus();
                }
            }
            if (persistSession) {
                try {
                    sessionStorage.removeItem(choicesKey);
                } catch (e) { }
            }
        }

        function renderChoices(options, save) {
            if (!choiceContainer) {
                return;
            }
            if (typeof save === 'undefined') {
                save = true;
            }
            choiceContainer.innerHTML = '';
            if (!options || options.length === 0) {
                clearChoices();
                return;
            }
            for (var i = 0; i < options.length; i++) {
                (function (opt) {
                    var btn = document.createElement('button');
                    btn.type = 'button';
                    btn.className = 'choice-btn';
                    if (opt.value || opt.key) {
                        btn.dataset.choiceValue = opt.value || opt.key;
                    }
                    btn.textContent = opt.label || opt.text;
                    btn.addEventListener('click', function () {
                        var val = opt.key;
                        clearChoices();
                        appendText('> ' + val + '\n');
                        driver.sendInput(val);
                    });
                    choiceContainer.appendChild(btn);
                })(options[i]);
            }
            removeClass(choiceContainer, 'hidden');
            scrollToBottom();
            if (save && persistSession) {
                try {
                    sessionStorage.setItem(choicesKey, JSON.stringify(options));
                } catch (e) { }
            }
        }

        window.renderChoices = renderChoices;
        window.clearChoices = clearChoices;

        if (persistSession) {
            try {
                var savedTranscript = sessionStorage.getItem(transcriptKey);
                if (savedTranscript) {
                    output.appendChild(document.createTextNode(savedTranscript));
                    scrollToBottom();
                }
                var savedChoices = sessionStorage.getItem(choicesKey);
                if (savedChoices) {
                    var parsedChoices = JSON.parse(savedChoices);
                    if (parsedChoices && parsedChoices.length > 0) {
                        renderChoices(parsedChoices, false);
                    }
                }
            } catch (e) { }
        }

        function handleOutput(text) {
            if (!text) {
                return;
            }
            if (text.slice(-2) === '> ') {
                text = text.slice(0, -2);
            } else if (text.slice(-1) === '>') {
                text = text.slice(0, -1);
            }
            var lines = text.split('\n');
            for (var idx = 0; idx < lines.length; idx++) {
                var line = lines[idx];
                var trimmed = trimStr(line);
                var standaloneTags = trimmed.match(/<#[\s\S]*?#>/g);
                if (standaloneTags && trimmed.replace(/<#[\s\S]*?#>/g, '') === '') {
                    for (var ti = 0; ti < standaloneTags.length; ti++) {
                        parseTag(standaloneTags[ti], false);
                    }
                    continue;
                }
                if (idx < lines.length - 1) {
                    appendFormattedChunk(line, true);
                } else if (line) {
                    appendFormattedChunk(line, false);
                }
            }
            scrollToBottom();
        }

        function handleStatus(text) {
            if (!statusBar) {
                return;
            }
            statusBar.innerHTML = '';
            if (!text) {
                addClass(statusBar, 'hidden');
                return;
            }
            removeClass(statusBar, 'hidden');
            var raw = String(text);
            var tagRe = /<#([\s\S]*?)#>/g;
            var statusStyle = createStyleTracker();
            var lastIdx = 0;
            var match;
            function appendStatusText(chunk) {
                if (!chunk) {
                    return;
                }
                var cls = styleTrackerClass(statusStyle);
                if (cls) {
                    var span = document.createElement('span');
                    span.className = cls;
                    span.appendChild(document.createTextNode(chunk));
                    statusBar.appendChild(span);
                } else {
                    statusBar.appendChild(document.createTextNode(chunk));
                }
            }
            while ((match = tagRe.exec(raw)) !== null) {
                appendStatusText(raw.slice(lastIdx, match.index));
                var cmd = parseStyleCommand(trimStr(match[1]));
                if (cmd) {
                    applyStyleCommandTo(statusStyle, cmd);
                }
                lastIdx = tagRe.lastIndex;
            }
            appendStatusText(raw.slice(lastIdx));
        }

        function onReady() {
            if (loading) {
                addClass(loading, 'hidden');
            }
            if (gameContainer && gameContainer.style.display === 'none') {
                gameContainer.style.display = '';
            }
            if (typeof input.focus === 'function') {
                input.focus();
            }
        }

        var commandHistory = [];
        var historyIndex = -1;
        var historyDraft = '';

        function recordHistory(val) {
            if (val && trimStr(val) !== '') {
                commandHistory.push(val);
            }
            historyIndex = -1;
            historyDraft = '';
        }

        function moveCaretToEnd() {
            try {
                if (typeof input.setSelectionRange === 'function') {
                    input.setSelectionRange(input.value.length, input.value.length);
                }
            } catch (e) { }
        }

        if (input && typeof input.addEventListener === 'function') {
            input.addEventListener('keydown', function (e) {
                var key = e.key || '';
                var isUp = key === 'ArrowUp' || (!key && e.keyCode === 38);
                var isDown = key === 'ArrowDown' || (!key && e.keyCode === 40);
                if (!isUp && !isDown) {
                    return;
                }
                if (e.altKey || e.ctrlKey || e.metaKey || e.shiftKey) {
                    return;
                }
                if (input.type === 'password') {
                    return;
                }
                e.preventDefault();
                if (isUp) {
                    if (commandHistory.length === 0 || historyIndex >= commandHistory.length - 1) {
                        return;
                    }
                    if (historyIndex === -1) {
                        historyDraft = input.value;
                    }
                    historyIndex++;
                    input.value = commandHistory[commandHistory.length - 1 - historyIndex];
                    moveCaretToEnd();
                } else {
                    if (historyIndex === -1) {
                        return;
                    }
                    if (historyIndex === 0) {
                        historyIndex = -1;
                        input.value = historyDraft;
                    } else {
                        historyIndex--;
                        input.value = commandHistory[commandHistory.length - 1 - historyIndex];
                    }
                    moveCaretToEnd();
                }
            });
        }

        if (formElement) {
            formElement.onsubmit = function (e) {
                e.preventDefault();
                var val = input.value;
                input.value = '';
                clearChoices();

                var isPassword = (input.type === 'password');
                if (!isPassword) {
                    recordHistory(val);
                }
                input.type = 'text';
                input.placeholder = 'Type a command...';

                var displayVal = isPassword ? '********' : val;
                appendText('> ' + displayVal + '\n');

                driver.sendInput(val);
            };
        }

        document.addEventListener('click', function (e) {
            if (!gameContainer || !e || !e.target || !gameContainer.contains(e.target)) {
                return;
            }
            if (typeof input.focus === 'function') {
                input.focus();
            }
        });
        document.addEventListener('keydown', function (e) {
            if (e.key === 'Tab' || e.keyCode === 9) {
                var active = document.activeElement;
                if (!gameContainer || !active || !gameContainer.contains(active)) {
                    return;
                }
                e.preventDefault();
                if (typeof input.focus === 'function') {
                    input.focus();
                }
            }
        });

        driver.start({
            onOutput: handleOutput,
            onChoices: renderChoices,
            onClearChoices: clearChoices,
            onStatus: handleStatus,
            onReady: onReady
        });
    }

    var IFShell = {
        mount: mount,
        registerTag: registerTag,
        unregisterTag: unregisterTag,
        registerTagParser: registerTagParser,
        createServerDriver: createServerDriver,
        createWasmDriver: createWasmDriver,
        createJsDriver: createJsDriver,
        clearSessionStorage: clearSessionStorage
    };

    window.IFShell = IFShell;

    if (typeof window.IF_TAGS === 'object' && window.IF_TAGS) {
        for (var tagKey in window.IF_TAGS) {
            if (Object.prototype.hasOwnProperty.call(window.IF_TAGS, tagKey)) {
                registerTag(tagKey, window.IF_TAGS[tagKey]);
            }
        }
    }
    if (Object.prototype.toString.call(window.IF_TAG_PARSERS) === '[object Array]') {
        for (var pi = 0; pi < window.IF_TAG_PARSERS.length; pi++) {
            registerTagParser(window.IF_TAG_PARSERS[pi]);
        }
    }

    function bootServerMode() {
        function start(id) {
            if (id) {
                window.IF_GAME_ID = id;
            }
            mount(createServerDriver(), { persistSession: true, gameId: id || window.IF_GAME_ID || '' });
        }
        if (typeof fetch === 'function') {
            fetch('/api/meta').then(function (r) {
                return r.ok ? r.json() : null;
            }).then(function (meta) {
                start(meta && meta.id ? meta.id : '');
            }).catch(function () {
                start('');
            });
        } else {
            start('');
        }
    }

    if (!window.IF_MANUAL_BOOT) {
        if (typeof window.IFGame === 'object' && window.IFGame && typeof window.IFGame.create === 'function') {
            mount(createJsDriver(window.IFGame), { persistSession: false, gameId: (window.IFGame.meta && window.IFGame.meta.id) || '' });
        } else if (typeof window.Go === 'function') {
            mount(createWasmDriver(window.IF_WASM_URL || 'if-wasm.wasm'), { persistSession: false, gameId: window.IF_GAME_ID || '' });
        } else {
            bootServerMode();
        }
    }
})();
