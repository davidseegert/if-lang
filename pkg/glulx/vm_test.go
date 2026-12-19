package glulx

import (
	"testing"

	"github.com/davidseegert/if-lang/internal/testvm"
)

func runTestGlulxVM(t *testing.T, story []byte, inputs []string) string {
	t.Helper()
	out, err := testvm.RunGlulx(story, inputs)
	if err != nil {
		t.Fatalf("%v\nOutput so far:\n%s", err, out)
	}
	return out
}
