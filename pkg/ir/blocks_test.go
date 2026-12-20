package ir

import (
	"reflect"
	"strings"
	"testing"
)

func TestScriptBlockParenNormalization(t *testing.T) {
	content := "Own Stack Room\n! ok\n    : print + (+ 1 1) (+ 7 4)\n"
	room, err := parseRoomContent("main", content, true)
	if err != nil {
		t.Fatalf("parseRoomContent: %v", err)
	}
	if len(room.Commands) != 1 {
		t.Fatalf("expected 1 command, got %d", len(room.Commands))
	}
	cmd := room.Commands[0]
	if len(cmd.Body) != 1 {
		t.Fatalf("expected 1 body node, got %#v", cmd.Body)
	}
	script, ok := cmd.Body[0].(ScriptNode)
	if !ok {
		t.Fatalf("expected ScriptNode, got %T", cmd.Body[0])
	}
	want := []string{"print", "+", "(", "+", "1", "1", ")", "(", "+", "7", "4", ")"}
	if !reflect.DeepEqual(script.Tokens, want) {
		t.Fatalf("normalized tokens = %#v, want %#v", script.Tokens, want)
	}
}

func TestScriptBlockParenValidationErrors(t *testing.T) {
	cases := []struct {
		name    string
		content string
		want    string
	}{
		{
			name:    "unmatched open",
			content: "Room\n! bad\n    : print (+ 1 2\n",
			want:    "unmatched '('",
		},
		{
			name:    "unmatched close",
			content: "Room\n! bad\n    : print 1 + 2)\n",
			want:    "unmatched ')'",
		},
		{
			name:    "unmatched condition open",
			content: "Room\n! bad\n    ? = (+ 1 1 1\n        Never\n",
			want:    "unmatched '('",
		},
		{
			name:    "unmatched choice condition close",
			content: "Room\n! bad\n    > Pick:\n        0 Option ? = 1 + 2)\n            Nope\n",
			want:    "unmatched ')'",
		},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			_, err := parseRoomContent("bad", tt.content, true)
			if err == nil {
				t.Fatalf("expected validation error containing %q", tt.want)
			}
			if !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("error = %q, want substring %q", err.Error(), tt.want)
			}
		})
	}
}
