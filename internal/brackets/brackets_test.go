package brackets

import "testing"

func TestGuidanceCoversEveryBracket(t *testing.T) {
	t.Parallel()
	guidance := Guidance()
	if len(guidance) != Max-Min+1 {
		t.Errorf("guidance has %d entries, want %d", len(guidance), Max-Min+1)
	}
	for bracket := Min; bracket <= Max; bracket++ {
		if guidance[bracket] == "" {
			t.Errorf("no guidance for bracket %d", bracket)
		}
	}
}
