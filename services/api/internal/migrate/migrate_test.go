// SPDX-License-Identifier: AGPL-3.0-or-later

package migrate

import (
	"testing"
	"testing/fstest"
)

func TestLoadOrdersAndChecksums(t *testing.T) {
	fsys := fstest.MapFS{
		"0002_second.sql": {Data: []byte("select 2;")},
		"0001_first.sql":  {Data: []byte("select 1;")},
	}

	migrations, err := Load(fsys)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if len(migrations) != 2 {
		t.Fatalf("got %d migrations", len(migrations))
	}
	if migrations[0].Version != 1 || migrations[1].Version != 2 {
		t.Fatalf("migrations are not ordered: %d, %d", migrations[0].Version, migrations[1].Version)
	}
	if migrations[0].Name != "first" {
		t.Errorf("name = %q, want first", migrations[0].Name)
	}
	if len(migrations[0].Checksum) != 64 {
		t.Errorf("checksum is not a sha256 hex string: %q", migrations[0].Checksum)
	}
	if migrations[0].Checksum == migrations[1].Checksum {
		t.Error("different bodies must have different checksums")
	}
}

func TestLoadRejectsBadNames(t *testing.T) {
	cases := map[string]fstest.MapFS{
		"no prefix":    {"init.sql": {Data: []byte("select 1;")}},
		"non numeric":  {"abc_init.sql": {Data: []byte("select 1;")}},
		"zero version": {"0000_init.sql": {Data: []byte("select 1;")}},
		"no label":     {"0001_.sql": {Data: []byte("select 1;")}},
	}
	for name, fsys := range cases {
		if _, err := Load(fsys); err == nil {
			t.Errorf("%s: expected an error", name)
		}
	}
}

func TestLoadRejectsEmptyAndDuplicate(t *testing.T) {
	empty := fstest.MapFS{"0001_init.sql": {Data: []byte("   \n")}}
	if _, err := Load(empty); err == nil {
		t.Error("empty migration must be rejected")
	}

	dup := fstest.MapFS{
		"0001_a.sql": {Data: []byte("select 1;")},
		"0001_b.sql": {Data: []byte("select 2;")},
	}
	if _, err := Load(dup); err == nil {
		t.Error("duplicate version must be rejected")
	}

	none := fstest.MapFS{}
	if _, err := Load(none); err == nil {
		t.Error("no migrations must be rejected")
	}
}
