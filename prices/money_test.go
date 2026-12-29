package prices

import "testing"

func TestParse(t *testing.T) {
	t.Parallel()
	for text, want := range map[string]Money{"0.29": 29, "1234.5": 123450, "3": 300} {
		if got, ok := Parse(text); !ok || got != want {
			t.Errorf("Parse(%q) = %d, %t; want %d", text, got, ok, want)
		}
	}
	for _, text := range []string{"", "0", "0.00", "-1", "NaN", "Inf", "abc"} {
		if got, ok := Parse(text); ok {
			t.Errorf("Parse(%q) = %d, want no price", text, got)
		}
	}
}
