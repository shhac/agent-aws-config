package ini

import (
	"strings"
	"testing"
)

const messy = `# file comment

[default]
region = eu-west-1

# about dev
[profile dev]   # trailing
Region=eu-west-1
s3 =
  max_concurrent_requests = 20

  addressing_style = path
role_arn : arn:aws:iam::111111111111:role/R
; between
output = json

[sso-session corp]
sso_region = eu-west-1`

func TestUntouchedDocumentRendersByteForByte(t *testing.T) {
	for _, text := range []string{"", "\n", messy, messy + "\n", strings.ReplaceAll(messy, "\n", "\r\n"), "stray\n[a]\nb\n", "[a]\n [b]\n"} {
		if got := Parse(text).String(); got != text {
			t.Errorf("round trip changed the text\n got %q\nwant %q", got, text)
		}
	}
}

func FuzzRoundTrip(f *testing.F) {
	f.Add(messy)
	f.Add("[a]\r\nb=c\r\n  d")
	f.Fuzz(func(t *testing.T, text string) {
		d := Parse(text)
		if got := d.String(); got != text {
			t.Fatalf("got %q want %q", got, text)
		}
		d.Problems()
		for _, s := range d.Sections() {
			for _, setting := range s.Settings() {
				s.Set(setting.Key, "v")
				s.Delete(setting.Key)
			}
		}
	})
}

func section(t *testing.T, d *Document, name string) *Section {
	t.Helper()
	for _, s := range d.Sections() {
		if s.Name() == name {
			return s
		}
	}
	t.Fatalf("no section %q", name)
	return nil
}

func TestSettings(t *testing.T) {
	dev := section(t, Parse(messy), "profile dev")
	region, _ := dev.Get("region")
	role, _ := dev.Get("role_arn")
	s3, _ := dev.Get("s3")
	if region.Value != "eu-west-1" || role.Value != "arn:aws:iam::111111111111:role/R" {
		t.Errorf("region %q role %q", region.Value, role.Value)
	}
	if len(s3.Nested) != 2 {
		t.Errorf("nested = %q", s3.Nested)
	}
}

func TestIndentationFollowsConfigparser(t *testing.T) {
	siblings := section(t, Parse("[a]\n  region = x\n  output = json\n"), "a")
	if got := len(siblings.Settings()); got != 2 {
		t.Errorf("equally indented keys are siblings, got %d settings", got)
	}
	swallowed := section(t, Parse("[a]\nregion = x\n [b]\noutput = json\n"), "a")
	if region, _ := swallowed.Get("region"); len(region.Nested) != 1 {
		t.Errorf("a header indented below a setting belongs to it, got %+v", region)
	}
}

func TestEditsTouchOnlyTheirOwnLine(t *testing.T) {
	d := Parse(messy)
	dev := section(t, d, "profile dev")
	dev.Set("region", "us-east-1")
	dev.Set("role_arn", "arn:x")
	dev.Set("source_profile", "base")
	dev.Rename("profile development")
	want := strings.NewReplacer(
		"Region=eu-west-1", "Region=us-east-1",
		"role_arn : arn:aws:iam::111111111111:role/R", "role_arn : arn:x",
		"output = json\n", "output = json\nsource_profile = base\n",
		"[profile dev]", "[profile development]",
	).Replace(messy)
	if got := d.String(); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

func TestDeleteTakesNestedLines(t *testing.T) {
	d := Parse("[a]\ns3 =\n  x = 1\n\n  y = 2\nregion = r\n")
	section(t, d, "a").Delete("s3")
	if got := d.String(); got != "[a]\nregion = r\n" {
		t.Errorf("got %q", got)
	}
}

func TestRemoveKeepsTheNextSectionsComment(t *testing.T) {
	d := Parse(messy)
	d.Remove(section(t, d, "default"))
	if got := d.String(); !strings.HasPrefix(got, "# file comment\n\n# about dev\n[profile dev]") {
		t.Errorf("got %q", got)
	}
}

func TestAppendAndInsertSeparateWithOneBlankLine(t *testing.T) {
	cases := map[string]string{
		"":                 "[new]\nk = v\n",
		"[a]\nx = 1":       "[a]\nx = 1\n\n[new]\nk = v\n",
		"[a]\nx = 1\n\n":   "[a]\nx = 1\n\n[new]\nk = v\n",
		"[a]\r\nx = 1\r\n": "[a]\r\nx = 1\r\n\r\n[new]\r\nk = v\r\n",
		"[a]":              "[a]\n\n[new]\nk = v\n",
	}
	for in, want := range cases {
		d := Parse(in)
		d.Append("new").Set("k", "v")
		if got := d.String(); got != want {
			t.Errorf("append to %q: got %q want %q", in, got, want)
		}
	}
	d := Parse("[a]\nx = 1\n\n[b]\ny = 2\n")
	d.InsertAfter(section(t, d, "a"), "new").Set("k", "v")
	if got, want := d.String(), "[a]\nx = 1\n\n[new]\nk = v\n\n[b]\ny = 2\n"; got != want {
		t.Errorf("insert: got %q want %q", got, want)
	}
}

func TestCopyFromDedentsSoTheSettingIsNotSwallowed(t *testing.T) {
	d := Parse("[a]\n  s3 =\n    x = 1\n[b]\nregion = r\n")
	b := section(t, d, "b")
	b.CopyFrom(section(t, d, "a"), "s3")
	if got := len(b.Settings()); got != 2 {
		t.Errorf("got %d settings in %q", got, d.String())
	}
}

func TestProblems(t *testing.T) {
	cases := map[string]string{
		"[a]\nx = 1\n[a]\n":       "section [a] is repeated",
		"[a]\nx = 1\nX = 2\n":     "x is repeated in [a]",
		"[a]\nx = 1\nnonsense\n":  "expected `key = value`",
		"\ufeff[a]\nx = 1\n":      "text before the first section",
		"# fine\n[a]\nx=1\n  y\n": "",
	}
	for in, want := range cases {
		problems := Parse(in).Problems()
		if want == "" {
			if len(problems) != 0 {
				t.Errorf("%q: unexpected %v", in, problems)
			}
			continue
		}
		if len(problems) != 1 || problems[0].Message != want {
			t.Errorf("%q: got %v want %q", in, problems, want)
		}
	}
}

func TestAddedSettingMatchesTheSectionsIndentation(t *testing.T) {
	d := Parse("[a]\n  region = r\n [b]\nx = 1\n")
	section(t, d, "a").Set("output", "json")
	if got, want := d.String(), "[a]\n  region = r\n  output = json\n [b]\nx = 1\n"; got != want {
		t.Errorf("got %q want %q", got, want)
	}
}

func TestIntactCatchesASwallowedSection(t *testing.T) {
	d := Parse("[a]\n [b]\nx = 1\n")
	if !d.Intact() {
		t.Fatal("an unedited document is intact")
	}
	section(t, d, "a").Set("region", "r")
	if d.Intact() {
		t.Errorf("[b] is now part of region: %q", d.String())
	}
}

func TestCommentsStayWithTheHeaderBelow(t *testing.T) {
	for _, gap := range []string{"", "\n"} {
		text := "[a]\nx = 1\n" + gap + "# about b\n[b]\ny = 2\n"
		d := Parse(text)
		a := section(t, d, "a")
		d.InsertAfter(a, "new").Set("k", "v")
		if got, want := d.String(), "[a]\nx = 1\n\n[new]\nk = v\n\n# about b\n[b]\ny = 2\n"; got != want {
			t.Errorf("insert: got %q want %q", got, want)
		}
		d.Remove(a)
		d.Remove(section(t, d, "new"))
		if got := d.String(); got != "# about b\n[b]\ny = 2\n" {
			t.Errorf("remove: got %q", got)
		}
	}
}

func TestSetReplacesTheWholeValue(t *testing.T) {
	d := Parse("[a]\nx = 1\n  more\ny = 2\n")
	section(t, d, "a").Set("x", "3")
	if got := d.String(); got != "[a]\nx = 3\ny = 2\n" {
		t.Errorf("got %q", got)
	}
}

func TestLoneCarriageReturnEndsALine(t *testing.T) {
	const text = "[a]\nregion = one\routput = json\r\nx = 1"
	d := Parse(text)
	a := section(t, d, "a")
	if got, _ := a.Get("output"); got.Value != "json" || len(a.Settings()) != 3 || d.String() != text {
		t.Errorf("got %q in %q", got.Value, d.String())
	}
}
