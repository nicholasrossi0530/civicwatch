package config

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestLocalOverlayMergesWatchLists(t *testing.T) {
	dir := t.TempDir()
	wd, _ := os.Getwd()
	t.Cleanup(func() { os.Chdir(wd) })
	os.Chdir(dir)
	os.Mkdir(filepath.Join(dir, "cities"), 0o755)
	write := func(name, body string) {
		if err := os.WriteFile(filepath.Join(dir, "cities", name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("town.json", `{"slug":"town","watch":{"developments":["Public Park","Main Plaza"],"money_threshold":5}}`)

	c, err := LoadCity("town")
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"Public Park", "Main Plaza"}; !reflect.DeepEqual(c.Watch.Developments, want) {
		t.Fatalf("no overlay: got %v want %v", c.Watch.Developments, want)
	}

	write("town.local.json", `{"watch":{"developments":["Home Estates","main plaza"],"home_subdivision":"Home Estates"}}`)
	c, err = LoadCity("town")
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"Public Park", "Main Plaza", "Home Estates"}; !reflect.DeepEqual(c.Watch.Developments, want) {
		t.Fatalf("overlay: got %v want %v", c.Watch.Developments, want)
	}
	if c.Watch.HomeSubdivision != "Home Estates" || c.Watch.MoneyThreshold != 5 {
		t.Fatalf("scalars: %+v", c.Watch)
	}
}
