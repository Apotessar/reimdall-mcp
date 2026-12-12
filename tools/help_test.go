package tools

import "testing"

func TestRichText(t *testing.T) {
	in := "<h2>Titel</h2><p>Erste&nbsp;Zeile<br>zweite</p><ul><li>a</li><li>b</li></ul>"
	if got := richText(in); got != "Titel\nErste Zeile\nzweite\n- a\n- b" {
		t.Fatalf("%q", got)
	}
}
