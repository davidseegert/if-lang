package ir

import (
	"reflect"
	"testing"
)

func TestExpandCommandPatternTokens(t *testing.T) {
	cases := []struct {
		name   string
		tokens []string
		want   [][]string
	}{
		{
			name:   "no optional words",
			tokens: []string{"take", "<object$item>"},
			want:   [][]string{{"take", "<object$item>"}},
		},
		{
			name:   "attached comma",
			tokens: []string{"hang", "<object$item>,", "up"},
			want: [][]string{
				{"hang", "<object$item>"},
				{"hang", "<object$item>", "up"},
			},
		},
		{
			name:   "standalone comma and multiple optional words",
			tokens: []string{"Greet", "@hook", ",", "Politely", "Now"},
			want: [][]string{
				{"greet", "@hook"},
				{"greet", "@hook", "politely"},
				{"greet", "@hook", "now"},
				{"greet", "@hook", "politely", "now"},
			},
		},
		{
			name:   "missing required word",
			tokens: []string{",", "up"},
			want:   nil,
		},
		{
			name:   "anonymous text shorthand",
			tokens: []string{"Hang", "<object$item>", "on", "_"},
			want: [][]string{
				{"hang", "<object$item>", "on", "<text&__if_anon_3>"},
			},
		},
		{
			name:   "anonymous text tag",
			tokens: []string{"Hang", "<object$item>", "on", "<text>"},
			want: [][]string{
				{"hang", "<object$item>", "on", "<text&__if_anon_3>"},
			},
		},
		{
			name:   "all anonymous placeholder types",
			tokens: []string{"Do", "<object>", "<word>", "<number>", "<float>"},
			want: [][]string{
				{"do", "<object&__if_anon_1>", "<word&__if_anon_2>", "<number&__if_anon_3>", "<float&__if_anon_4>"},
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := ExpandCommandPatternTokens(tc.tokens)
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("ExpandCommandPatternTokens(%v) = %v, want %v", tc.tokens, got, tc.want)
			}
		})
	}
}
