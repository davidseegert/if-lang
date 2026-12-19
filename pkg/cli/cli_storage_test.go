package cli

import "testing"

func TestUsePersistentActiveState(t *testing.T) {
	cases := []struct {
		name    string
		debug   bool
		cmdSet  bool
		session string
		reset   bool
		want    bool
	}{
		{name: "prod default RAM", want: false},
		{name: "debug disk", debug: true, want: true},
		{name: "cmd disk", cmdSet: true, want: true},
		{name: "session disk", session: "bot1", want: true},
		{name: "reset disk", reset: true, want: true},
		{name: "debug with cmd disk", debug: true, cmdSet: true, want: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := usePersistentActiveState(tc.debug, tc.cmdSet, tc.session, tc.reset); got != tc.want {
				t.Fatalf("usePersistentActiveState(%v, %v, %q, %v) = %v, want %v",
					tc.debug, tc.cmdSet, tc.session, tc.reset, got, tc.want)
			}
		})
	}
}
