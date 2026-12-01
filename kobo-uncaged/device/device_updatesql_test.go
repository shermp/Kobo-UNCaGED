package device

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/shermp/Kobo-UNCaGED/uncaged/uc"
)

func updateSQLFor(t *testing.T, opts map[string]KuLibOptions) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, ".adds", "kobo-uncaged"), 0755); err != nil {
		t.Fatal(err)
	}
	str := func(s string) *string { return &s }
	num := func(f float64) *float64 { return &f }
	k := &Kobo{BKRootDir: dir, DBRootDir: dir, fw: "4.38.23852", KuConfig: &KuOptions{LibOptions: opts},
		LibInfo: uc.CalibreLibraryInfo{LibraryUUID: "lib-1"},
		MetadataMap: map[string]BookMeta{
			"file:///mnt/onboard/boxset.kepub.epub": {UpdatedBook: true, Meta: &uc.CalibreBookMeta{
				Title: "Box Set", Series: str("Discworld"), SeriesIndex: num(0), Tags: []string{"Fantasy"}}},
			"file:///mnt/onboard/standalone.kepub.epub": {Meta: &uc.CalibreBookMeta{
				Title: "Standalone", SeriesIndex: num(0), Tags: []string{"Crime"}}},
		}}
	if _, err := k.WriteUpdatedMetadataSQL(); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(dir, kuUpdatedSQL))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func lineFor(sql, book string) string {
	for _, l := range strings.Split(sql, "\n") {
		if strings.Contains(l, book) {
			return l
		}
	}
	return ""
}

// With no subtitle column chosen for the library, the Kobo's Subtitle must be left alone.
func TestUpdateSQLLeavesSubtitleWhenNoColumnChosen(t *testing.T) {
	sql := updateSQLFor(t, nil)
	if l := lineFor(sql, "boxset"); l == "" || strings.Contains(l, "Subtitle") {
		t.Errorf("Subtitle must not be written when no subtitle column is chosen: %q", l)
	}
	sql = updateSQLFor(t, map[string]KuLibOptions{"lib-1": {SubtitleColumn: "tags"}})
	if l := lineFor(sql, "boxset"); !strings.Contains(l, "`Subtitle`='Fantasy'") {
		t.Errorf("Subtitle should be written from the chosen column: %q", l)
	}
}

// Series number 0 is a real number for a book in a series; without a series it stays empty.
func TestUpdateSQLKeepsSeriesNumberZero(t *testing.T) {
	sql := updateSQLFor(t, nil)
	if l := lineFor(sql, "boxset"); !strings.Contains(l, "`SeriesNumber`='0'") {
		t.Errorf("series number 0 lost: %q", l)
	}
	if l := lineFor(sql, "standalone"); !strings.Contains(l, "`SeriesNumber`=NULL") {
		t.Errorf("a book without a series should have no series number: %q", l)
	}
}
