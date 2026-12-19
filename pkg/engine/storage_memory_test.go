package engine

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
)

func TestMemoryStorageCRUD(t *testing.T) {
	s := NewMemoryStorage()

	if s.Exists("a.if") {
		t.Fatal("expected missing key not to exist")
	}
	if _, err := s.Read("a.if"); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("expected ErrNotExist, got %v", err)
	}

	original := []byte("first")
	if err := s.Write("a.if", original); err != nil {
		t.Fatalf("Write: %v", err)
	}
	original[0] = 'X' // caller mutation must not affect stored data

	got, err := s.Read("a.if")
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	if string(got) != "first" {
		t.Fatalf("expected defensive copy, got %q", string(got))
	}
	got[0] = 'Y'
	got2, _ := s.Read("a.if")
	if string(got2) != "first" {
		t.Fatalf("read mutation must not affect stored data, got %q", string(got2))
	}

	if !s.Exists("a.if") {
		t.Fatal("expected key to exist")
	}

	if err := s.Rename("a.if", "b.if"); err != nil {
		t.Fatalf("Rename: %v", err)
	}
	if s.Exists("a.if") || !s.Exists("b.if") {
		t.Fatal("expected rename to move key")
	}
	if err := s.Rename("missing.if", "c.if"); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("expected ErrNotExist on missing rename, got %v", err)
	}

	if err := s.Delete("b.if"); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if s.Exists("b.if") {
		t.Fatal("expected deleted key not to exist")
	}
	if err := s.Delete("b.if"); err != nil {
		t.Fatalf("deleting missing key should be nil, got %v", err)
	}
}

func TestHybridStorageRoutesActiveStateToMemory(t *testing.T) {
	dir := t.TempDir()
	active := filepath.Join(dir, "save", "data", "_current.if")
	slot := filepath.Join(dir, "save", "data", "slot1.if")

	h := NewHybridStorage(func() string { return active }, NewOSStorage())

	if err := h.Write(active, []byte("active-state")); err != nil {
		t.Fatalf("write active: %v", err)
	}
	if _, err := os.Stat(active); !os.IsNotExist(err) {
		t.Fatalf("active state must not be written to disk, stat err=%v", err)
	}
	if !h.Exists(active) {
		t.Fatal("active state should exist in memory")
	}
	got, err := h.Read(active)
	if err != nil || string(got) != "active-state" {
		t.Fatalf("read active: %q, %v", string(got), err)
	}

	if err := h.Write(slot, []byte("slot-state")); err != nil {
		t.Fatalf("write slot: %v", err)
	}
	data, err := os.ReadFile(slot)
	if err != nil {
		t.Fatalf("slot file should be on disk: %v", err)
	}
	if string(data) != "slot-state" {
		t.Fatalf("unexpected slot content %q", string(data))
	}
	got, err = h.Read(slot)
	if err != nil || string(got) != "slot-state" {
		t.Fatalf("hybrid read slot: %q, %v", string(got), err)
	}

	if err := h.Delete(active); err != nil {
		t.Fatalf("delete active: %v", err)
	}
	if h.Exists(active) {
		t.Fatal("active state should be deleted from memory")
	}
	if !h.Exists(slot) {
		t.Fatal("slot file should remain on disk")
	}
}

func TestOSStorageUnaffectedByMemoryStorage(t *testing.T) {
	dir := t.TempDir()
	active := filepath.Join(dir, "_current.if")
	h := NewHybridStorage(func() string { return active }, NewOSStorage())

	if err := h.Write(active, []byte("ram")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(active); !os.IsNotExist(err) {
		t.Fatalf("expected active file to stay off disk, got err=%v", err)
	}
}
