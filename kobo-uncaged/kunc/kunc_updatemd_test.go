package kunc

import (
	"testing"

	"github.com/shermp/Kobo-UNCaGED/kobo-uncaged/device"
	"github.com/shermp/Kobo-UNCaGED/uncaged/uc"
)

// Calibre sends its metadata updates as one list. Every book must keep its own entry.
func TestUpdateMetadataKeepsEachBook(t *testing.T) {
	dir := t.TempDir()
	k := &device.Kobo{BKRootDir: dir, DBRootDir: dir, ContentIDprefix: "file:///mnt/onboard/",
		MetadataMap: map[string]device.BookMeta{}, KuConfig: &device.KuOptions{}}
	ku := New(k)
	mk := func(lpath, title, series string, idx float64, desc string) uc.CalibreBookMeta {
		s, d, i := series, desc, idx
		return uc.CalibreBookMeta{Lpath: lpath, Title: title, Series: &s, SeriesIndex: &i, Comments: &d}
	}
	list := []uc.CalibreBookMeta{
		mk("A/Discworld/Mort.kepub.epub", "Mort", "Discworld", 4, "Death takes an apprentice."),
		mk("B/Mars/Red Mars.kepub.epub", "Red Mars", "The Mars Trilogy", 1, "Colonising Mars."),
		mk("C/Reacher/Killing Floor.kepub.epub", "Killing Floor", "Jack Reacher", 1, "A drifter is arrested."),
	}
	if err := ku.UpdateMetadata(list); err != nil {
		t.Fatal(err)
	}
	for _, want := range list {
		got := k.MetadataMap["file:///mnt/onboard/"+want.Lpath].Meta
		if got == nil {
			t.Fatalf("%s: no metadata", want.Lpath)
		}
		if got.Title != want.Title || *got.Series != *want.Series || *got.Comments != *want.Comments {
			t.Errorf("%s: got title %q, series %q, description %q; want %q, %q, %q",
				want.Lpath, got.Title, *got.Series, *got.Comments, want.Title, *want.Series, *want.Comments)
		}
	}
}
