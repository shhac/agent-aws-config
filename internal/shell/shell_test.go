package shell

import "testing"

func TestSplit(t *testing.T) {
	cases := []struct {
		in   string
		want []string
		ok   bool
	}{
		{"profile dev", []string{"profile", "dev"}, true},
		{"profile\t \"my dev\"", []string{"profile", "my dev"}, true},
		{`a 'b "c' d\ e`, []string{"a", `b "c`, "d e"}, true},
		{`a ""`, []string{"a", ""}, true},
		{`a "b`, []string{"a", "b"}, false},
		{"", nil, true},
	}
	for _, c := range cases {
		words, ok := Split(c.in)
		if ok != c.ok || len(words) != len(c.want) {
			t.Errorf("%q: got %v ok=%v", c.in, words, ok)
			continue
		}
		for i, w := range words {
			if w.Text != c.want[i] {
				t.Errorf("%q word %d: got %q want %q", c.in, i, w.Text, c.want[i])
			}
		}
	}
}

func TestReplaceKeepsTheRest(t *testing.T) {
	text := `aws  --profile "old" --x old`
	words, _ := Split(text)
	got := Replace(text, []Replacement{{words[2], Quote("a b")}, {words[4], "new"}})
	if want := `aws  --profile "a b" --x new`; got != want {
		t.Errorf("got %q want %q", got, want)
	}
}

func TestQuoteRoundTrips(t *testing.T) {
	for _, s := range []string{"plain", "a b", `q"u\o`, "$HOME", ""} {
		words, ok := Split(Quote(s))
		if !ok || len(words) != 1 || words[0].Text != s {
			t.Errorf("%q became %v", s, words)
		}
	}
}
