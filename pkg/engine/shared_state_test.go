package engine

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

type syncMockIO struct {
	mu     sync.Mutex
	output []string
}

func (m *syncMockIO) Print(args ...interface{}) {
	m.mu.Lock()
	m.output = append(m.output, fmt.Sprint(args...))
	m.mu.Unlock()
}

func (m *syncMockIO) Printf(format string, args ...interface{}) {
	m.mu.Lock()
	m.output = append(m.output, fmt.Sprintf(format, args...))
	m.mu.Unlock()
}

func (m *syncMockIO) Println(args ...interface{}) {
	m.mu.Lock()
	m.output = append(m.output, fmt.Sprint(args...)+"\n")
	m.mu.Unlock()
}

func (m *syncMockIO) ReadInput() (string, error)    { return "", nil }
func (m *syncMockIO) ReadPassword() (string, error) { return "", nil }
func (m *syncMockIO) SetChoices([]ChoiceOption)     {}
func (m *syncMockIO) SetPrompt(string)              {}

func (m *syncMockIO) text() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return strings.Join(m.output, "")
}

func (m *syncMockIO) reset() {
	m.mu.Lock()
	m.output = nil
	m.mu.Unlock()
}

// sharedTestMudManager implements MudManager + SharedStateStore + TurnSerializer
// for deterministic multi-player tests without HTTP overhead.
type sharedTestMudManager struct {
	mu       sync.RWMutex
	turnMu   sync.Mutex
	sessions map[string]*Engine
	world    *WorldStore
	bcasts   []string
	locksMu  sync.Mutex
	locks    map[string]*sync.Mutex
}

func newSharedTestMudManager(t *testing.T, storage Storage, worldDir string) *sharedTestMudManager {
	t.Helper()
	ws, err := NewWorldStore(storage, worldDir)
	if err != nil {
		t.Fatalf("NewWorldStore failed: %v", err)
	}
	return &sharedTestMudManager{
		sessions: make(map[string]*Engine),
		world:    ws,
		locks:    make(map[string]*sync.Mutex),
	}
}

func (m *sharedTestMudManager) register(e *Engine) {
	m.mu.Lock()
	m.sessions[strings.ToLower(e.CurrentUser())] = e
	m.mu.Unlock()
}

func (m *sharedTestMudManager) Broadcast(roomName, message string) {
	m.mu.Lock()
	m.bcasts = append(m.bcasts, roomName+":"+message)
	for _, e := range m.sessions {
		if sameRoomRef(e.CurrentRoomName(), roomName) && e.IO != nil {
			e.IO.Println(message)
		}
	}
	m.mu.Unlock()
}

func (m *sharedTestMudManager) GetPlayersInRoom(roomName string) []string {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var out []string
	for _, e := range m.sessions {
		if sameRoomRef(e.CurrentRoomName(), roomName) && e.CurrentUser() != "" {
			out = append(out, e.CurrentDisplayName())
		}
	}
	return out
}

func (m *sharedTestMudManager) GetAllOnlineUsers() []string {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var out []string
	for _, e := range m.sessions {
		if e.CurrentUser() != "" {
			out = append(out, e.CurrentDisplayName())
		}
	}
	return out
}

func (m *sharedTestMudManager) SendToUser(username, message string) {
	m.mu.RLock()
	e := m.sessions[strings.ToLower(username)]
	m.mu.RUnlock()
	if e != nil && e.IO != nil {
		e.IO.Println(message)
	}
}

func (m *sharedTestMudManager) LockFile(filePath string) func() {
	m.locksMu.Lock()
	mu, ok := m.locks[filePath]
	if !ok {
		mu = &sync.Mutex{}
		m.locks[filePath] = mu
	}
	m.locksMu.Unlock()
	mu.Lock()
	return mu.Unlock
}

func (m *sharedTestMudManager) ReadUserKeyValue(username, filePath, key string) (string, bool, error) {
	m.mu.RLock()
	e := m.sessions[strings.ToLower(username)]
	m.mu.RUnlock()
	if e == nil {
		return "", false, os.ErrNotExist
	}
	v, ok := e.ReadKeyValueDirect(key)
	return v, ok, nil
}

func (m *sharedTestMudManager) WriteUserKeyValue(username, filePath, key, value string) error {
	m.mu.RLock()
	e := m.sessions[strings.ToLower(username)]
	m.mu.RUnlock()
	if e == nil {
		return os.ErrNotExist
	}
	e.WriteKeyValueDirect(key, value)
	return nil
}

func (m *sharedTestMudManager) DeleteUserKeyValue(username, filePath, key string) error {
	m.mu.RLock()
	e := m.sessions[strings.ToLower(username)]
	m.mu.RUnlock()
	if e == nil {
		return os.ErrNotExist
	}
	e.DeleteKeyValueDirect(key)
	return nil
}

func (m *sharedTestMudManager) LockTurn() func() {
	m.turnMu.Lock()
	return m.turnMu.Unlock
}

func (m *sharedTestMudManager) ReadSharedKeyValue(key string) (string, bool) {
	return m.world.ReadSharedKeyValue(key)
}

func (m *sharedTestMudManager) WriteSharedKeyValue(key, value string) {
	m.world.WriteSharedKeyValue(key, value)
}

func (m *sharedTestMudManager) DeleteSharedKeyValue(key string) {
	m.world.DeleteSharedKeyValue(key)
}

func (m *sharedTestMudManager) SnapshotSharedState() map[string]string {
	return m.world.SnapshotSharedState()
}

func (m *sharedTestMudManager) RewriteSharedValue(oldValue, newValue string) {
	m.world.RewriteSharedValue(oldValue, newValue)
}

func (m *sharedTestMudManager) UnsetSharedByValue(value string) {
	m.world.UnsetSharedByValue(value)
}

func (m *sharedTestMudManager) FlushSharedState() error {
	return m.world.FlushSharedState()
}

func setupSharedMudGame(t *testing.T, files map[string]string) (string, string, *sharedTestMudManager, func(username string) (*Engine, *syncMockIO)) {
	t.Helper()
	tmpDir := t.TempDir()
	gameDir := filepath.Join(tmpDir, "data")
	for rel, content := range files {
		full := filepath.Join(gameDir, rel)
		if err := os.MkdirAll(filepath.Dir(full), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0644); err != nil {
			t.Fatal(err)
		}
	}
	worldDir := filepath.Join(tmpDir, "save", "data", "_world")
	storage := NewOSStorage()
	mgr := newSharedTestMudManager(t, storage, worldDir)

	newPlayer := func(username string) (*Engine, *syncMockIO) {
		io := &syncMockIO{}
		e, err := NewEngineWithStorage(io, gameDir, false, true, mgr, storage)
		if err != nil {
			t.Fatalf("NewEngineWithStorage failed: %v", err)
		}
		e.BasePath = tmpDir
		e.bootstrapRuntime("EN")
		if username != "" {
			_ = e.CreateUser(username, HashPassword("pw"))
			e.SetCurrentUser(username)
			mgr.register(e)
		}
		e.writeKeyValue(e.getCurrentFilePath(), "$_room", "#_main")
		e.SetScriptContext("#_main", "")
		return e, io
	}
	return tmpDir, worldDir, mgr, newPlayer
}

func TestSharedVariablesShardingUnsetAndLookPreservation(t *testing.T) {
	_, worldDir, mgr, newPlayer := setupSharedMudGame(t, map[string]string{
		"variables.if": "$* world_day 1\n$ personal_score 0\n",
		"rooms/_main.if": `$* gate_open false
$ visited false
Gate $gate_open Day $world_day Score $personal_score User $_mud_user Player $_player Name $_player_name

! open_gate
    : set $gate_open true
    : set $$world_day + $$world_day 1
    : set $personal_score 10
    : mud_broadcast "The gate opens!"

! reset_gate
    : unset $gate_open

! check
    Gate $gate_open Day $world_day Score $personal_score

! look
    : look
`,
	})

	alice, aliceIO := newPlayer("Alice")
	bob, bobIO := newPlayer("Bob")

	// Alice mutates shared and personal variables
	alice.RunTurn("open_gate")

	// Verify broadcast delivered to both players in room
	if !strings.Contains(bobIO.text(), "The gate opens!") {
		t.Fatalf("expected Bob to receive mud_broadcast, got %q", bobIO.text())
	}

	// Bob checks: sees shared updates, personal score stays 0
	bobIO.reset()
	bob.RunTurn("check")
	bobOut := bobIO.text()
	if !strings.Contains(bobOut, "Gate true Day 2 Score 0") {
		t.Fatalf("Bob check = %q, want Gate true Day 2 Score 0", bobOut)
	}

	// Bob runs look: top-level `$* gate_open false` MUST NOT overwrite shared state
	bobIO.reset()
	bob.RunTurn("look")
	lookOut := bobIO.text()
	if !strings.Contains(lookOut, "Gate true Day 2 Score 0 User bob Player @_player Name Bob") {
		t.Fatalf("Bob look = %q, expected preserved shared state and $_mud_user/$_player/$_player_name", lookOut)
	}

	// Verify sharded files on disk under _world/
	roomShard := filepath.Join(worldDir, "rooms", "_main.if")
	globalShard := filepath.Join(worldDir, "variables.if")
	roomBytes, err := os.ReadFile(roomShard)
	if err != nil {
		t.Fatalf("expected room shard %s: %v", roomShard, err)
	}
	if !strings.Contains(string(roomBytes), "#_main$gate_open true") {
		t.Fatalf("room shard content = %q, want #_main$gate_open true", string(roomBytes))
	}
	globalBytes, err := os.ReadFile(globalShard)
	if err != nil {
		t.Fatalf("expected global shard %s: %v", globalShard, err)
	}
	if !strings.Contains(string(globalBytes), "$$world_day 2") {
		t.Fatalf("global shard content = %q, want $$world_day 2", string(globalBytes))
	}

	// Reload WorldStore from disk and verify persistence
	reloaded, err := NewWorldStore(NewOSStorage(), worldDir)
	if err != nil {
		t.Fatalf("reload WorldStore: %v", err)
	}
	if v, ok := reloaded.ReadSharedKeyValue("#_main$gate_open"); !ok || v != "true" {
		t.Fatalf("reloaded #_main$gate_open = %q (%v), want true", v, ok)
	}
	if v, ok := reloaded.ReadSharedKeyValue("$$world_day"); !ok || v != "2" {
		t.Fatalf("reloaded $$world_day = %q (%v), want 2", v, ok)
	}

	// Unset removes shared key and cleans up empty room shard
	aliceIO.reset()
	alice.RunTurn("reset_gate")
	bobIO.reset()
	bob.RunTurn("check")
	if !strings.Contains(bobIO.text(), "Gate false") {
		t.Fatalf("after unset Bob got %q, want Gate false", bobIO.text())
	}
	if _, err := os.Stat(roomShard); !os.IsNotExist(err) {
		t.Fatalf("expected empty room shard %s to be deleted after unset", roomShard)
	}

	// Unauthenticated user can read shared state but cannot mutate it
	anon, anonIO := newPlayer("")
	anon.RunTurn("check")
	if !strings.Contains(anonIO.text(), "Day 2") {
		t.Fatalf("anon should read shared Day 2, got %q", anonIO.text())
	}
	anonIO.reset()
	anon.RunTurn("open_gate")
	if v, ok := mgr.ReadSharedKeyValue("#_main$gate_open"); ok && v == "true" {
		t.Fatalf("unauthenticated user must not mutate shared variable")
	}
}

func TestSharedUniqueObjectsContainersGiveAndLifecycle(t *testing.T) {
	_, worldDir, _, newPlayer := setupSharedMudGame(t, map[string]string{
		"objects/container.if": `@ container
    $ open false
    ! open
        : set $open true
        Opened.
`,
		"objects/crown.if": `@* golden_crown
@ crown
    $ _location #_main
    $ polished false
    A golden crown.
    ! polish
        : set $polished true
    ! take
        : player_take @golden_crown
    ! drop
        : player_drop @golden_crown
    ! destroy
        : player_use @golden_crown
`,
		"objects/guild_chest.if": `@* guild_chest < container
    $ _location #_main
    A heavy guild chest.
`,
		"objects/ruby.if": `@* ruby
    $ _location @guild_chest
    A glowing ruby.
`,
		"objects/bag.if": `@ bag < container
    $ _location #_main
    A personal bag.
`,
		"rooms/_main.if": `Vault room.
! status
    HAS_CROWN ..
    : print player_has @golden_crown
    HOLDER ..
    : print object_holder @golden_crown
    PARENT ..
    : print object_parent @golden_crown
    HAS_RUBY ..
    : print player_has @ruby
    HERE ..
    %o objects_here
        $o
    INV ..
    %i player_inventory
        $i
! open_chest
    : set @guild_chest$open true
! chest_open
    : print @guild_chest$open
! take_chest
    : player_take @guild_chest
! put_crown_in_bag
    : object_move @golden_crown @bag
! give_crown_bob
    : mud_give "Bob" @golden_crown 1
! rename_bob
    : mud_change_username "Robert"
! delete_me
    : mud_delete_user "Robert"
`,
	})

	alice, aliceIO := newPlayer("Alice")
	bob, bobIO := newPlayer("Bob")

	// Alice opens shared @* guild_chest (inheriting $ _open from personal template < container)
	alice.RunTurn("open_chest")
	bobIO.reset()
	bob.RunTurn("chest_open")
	if !strings.Contains(bobIO.text(), "true") {
		t.Fatalf("Bob should see @* guild_chest $_open=true, got %q", bobIO.text())
	}

	// Alice takes unique @* golden_crown and polishes it
	alice.RunTurn("take crown")
	alice.RunTurn("polish crown")
	// Examining @* golden_crown must NOT reset $polished back to false
	alice.RunTurn("crown")
	if v, ok := alice.getVariable("@golden_crown$polished"); !ok || v != "true" {
		t.Fatalf("after examine @golden_crown$polished = %q (%v), want true", v, ok)
	}

	// Alice has crown (parent normalized to _inventory, holder = alice); Bob does NOT
	aliceIO.reset()
	alice.RunTurn("status")
	aOut := aliceIO.text()
	if !strings.Contains(aOut, "HAS_CROWN true") || !strings.Contains(aOut, "HOLDER alice") || !strings.Contains(aOut, "PARENT @_player") {
		t.Fatalf("Alice status unexpected: %q", aOut)
	}

	bobIO.reset()
	bob.RunTurn("status")
	bOut := bobIO.text()
	if !strings.Contains(bOut, "HAS_CROWN false") || !strings.Contains(bOut, "HOLDER alice") || strings.Contains(bOut, "@golden_crown") {
		t.Fatalf("Bob status unexpected (should not see/hold crown): %q", bOut)
	}

	// Bob tries to take crown anyway (cannot steal/clone)
	bob.RunTurn("take crown")
	bobIO.reset()
	bob.RunTurn("status")
	if !strings.Contains(bobIO.text(), "HAS_CROWN false") {
		t.Fatalf("Bob must not be able to take Alice's unique shared crown")
	}

	// Object shard exists under _world/objects/golden_crown.if with _inventory:alice
	crownShard := filepath.Join(worldDir, "objects", "golden_crown.if")
	cb, err := os.ReadFile(crownShard)
	if err != nil {
		t.Fatalf("expected crown shard %s: %v", crownShard, err)
	}
	if !strings.Contains(string(cb), "@golden_crown$_location @_player:alice") {
		t.Fatalf("crown shard = %q, want @_player:alice", string(cb))
	}

	// Containment invariant: moving @* golden_crown into personal @ bag fails
	aliceIO.reset()
	alice.RunTurn("put_crown_in_bag")
	if !strings.Contains(aliceIO.text(), "ERROR: Cannot move shared object") {
		t.Fatalf("expected error moving shared object into personal bag, got %q", aliceIO.text())
	}

	// Transitive containment: Alice takes @* guild_chest containing @* ruby
	alice.RunTurn("take_chest")
	aliceIO.reset()
	alice.RunTurn("status")
	if !strings.Contains(aliceIO.text(), "HAS_RUBY true") {
		t.Fatalf("Alice should transitively hold @* ruby inside @* guild_chest, got %q", aliceIO.text())
	}
	bobIO.reset()
	bob.RunTurn("status")
	if !strings.Contains(bobIO.text(), "HAS_RUBY false") {
		t.Fatalf("Bob must not hold @* ruby inside Alice's @* guild_chest, got %q", bobIO.text())
	}

	// mud_give transfers unique @* golden_crown from Alice to Bob atomically
	alice.RunTurn("give_crown_bob")
	bobIO.reset()
	bob.RunTurn("status")
	if !strings.Contains(bobIO.text(), "HAS_CROWN true") || !strings.Contains(bobIO.text(), "HOLDER bob") {
		t.Fatalf("Bob should hold crown after mud_give, got %q", bobIO.text())
	}
	aliceIO.reset()
	alice.RunTurn("status")
	if !strings.Contains(aliceIO.text(), "HAS_CROWN false") {
		t.Fatalf("Alice should no longer hold crown after mud_give, got %q", aliceIO.text())
	}

	// RenameUser updates _inventory:bob -> _inventory:robert
	bob.RunTurn("rename_bob")
	bobIO.reset()
	bob.RunTurn("status")
	if !strings.Contains(bobIO.text(), "HOLDER robert") || !strings.Contains(bobIO.text(), "HAS_CROWN true") {
		t.Fatalf("renamed user Robert should still hold crown, got %q", bobIO.text())
	}

	// Delete user returns held @* crown to authored default (#_main)
	bob.RunTurn("delete_me")
	aliceIO.reset()
	alice.RunTurn("status")
	if !strings.Contains(aliceIO.text(), "PARENT #_main") || !strings.Contains(aliceIO.text(), "HOLDER PARENT") {
		t.Fatalf("crown should return to #_main after holder deleted, got %q", aliceIO.text())
	}
}

func TestSharedStateConcurrentStockAndUniqueGrab(t *testing.T) {
	_, _, _, newPlayer := setupSharedMudGame(t, map[string]string{
		"objects/torch.if": `@ torch
    A wooden torch.
`,
		"objects/relic.if": `@* relic
    $ _location #_main
    A unique relic.
`,
		"rooms/_main.if": `$* stock 5
Room.
! grab_torch
    ? > $stock 0
        : set $stock - $stock 1
        : player_take @torch
        GOT_TORCH
! grab_relic
    ? = "" object_holder @relic
        : player_take @relic
        GOT_RELIC
`,
	})

	const nPlayers = 16
	players := make([]*Engine, nPlayers)
	ios := make([]*syncMockIO, nPlayers)
	for i := 0; i < nPlayers; i++ {
		name := "player" + string(rune('a'+i))
		players[i], ios[i] = newPlayer(name)
	}

	var wg sync.WaitGroup
	for i := 0; i < nPlayers; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			players[idx].RunTurn("grab_torch")
			players[idx].RunTurn("grab_relic")
		}(i)
	}
	wg.Wait()

	torchWinners := 0
	relicWinners := 0
	for i := 0; i < nPlayers; i++ {
		out := ios[i].text()
		if strings.Contains(out, "GOT_TORCH") {
			torchWinners++
		}
		if strings.Contains(out, "GOT_RELIC") {
			relicWinners++
		}
	}
	if torchWinners != 5 {
		t.Fatalf("expected exactly 5 torch winners from stock 5, got %d", torchWinners)
	}
	if relicWinners != 1 {
		t.Fatalf("expected exactly 1 relic winner, got %d", relicWinners)
	}
	if v, ok := players[0].getVariable("#_main$stock"); !ok || v != "0" {
		t.Fatalf("final stock = %q (%v), want 0", v, ok)
	}
}

func TestSharedSyntaxSinglePlayerFallback(t *testing.T) {
	e, mockIO := setupTempGame(t, map[string]string{
		"variables.if": "$* world_day 1\n",
		"objects/crown.if": `@* golden_crown
    $ _location #_main
    A golden crown.
`,
		"rooms/_main.if": `$* gate_open false
Room.
! test
    : set $gate_open true
    : set $$world_day 3
    : player_take @golden_crown
    G $gate_open D $world_day H ..
    : print player_has @golden_crown
    P $_player OH ..
    : print object_holder @golden_crown
`,
	})
	e.writeKeyValue(e.getCurrentFilePath(), "$_room", "#_main")
	e.SetScriptContext("#_main", "")
	e.RunTurn("test")

	out := strings.Join(mockIO.Output, "")
	if !strings.Contains(out, "G true D 3 H true") {
		t.Fatalf("single-player output = %q", out)
	}
	if _, err := os.Stat(e.GetWorldDirPath()); !os.IsNotExist(err) {
		t.Fatalf("single-player must not create _world directory")
	}
}
