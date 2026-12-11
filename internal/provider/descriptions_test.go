package provider

import "testing"

func TestPlainDropsMarkdown(t *testing.T) {
	got := plain("Needs `policy:read`. See [the guide](https://decionis.com/docs).\nDefaults to `DECIONIS_API_KEY`.")
	want := "Needs policy:read. See the guide (https://decionis.com/docs). Defaults to DECIONIS_API_KEY."
	if got != want {
		t.Fatalf("plain:\n got %q\nwant %q", got, want)
	}
}
