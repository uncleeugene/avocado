package users

import (
	"database/sql"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestUsers(t *testing.T) {
	db, err := Open(filepath.Join(t.TempDir(), "u.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	u := &User{Name: "  Ann   Example ", Level: 10, Hotkeys: true}
	if err := db.Create(u, "secret12"); err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&User{Name: "ann example", Level: 10}, "x"); err != ErrExists {
		t.Errorf("a second Ann: %v", err)
	}
	got, err := db.ByName("ANN EXAMPLE")
	if err != nil || got.Name != "Ann Example" || !got.Hotkeys {
		t.Fatalf("%+v %v", got, err)
	}
	if ok, _ := db.CheckPassword(u.ID, "secret12"); !ok {
		t.Error("the right password is refused")
	}
	if ok, _ := db.CheckPassword(u.ID, "nope"); ok {
		t.Error("password")
	}
	for i := 0; i < 3; i++ {
		db.LoginFailed(u.ID, 3, time.Hour)
	}
	got, _ = db.ByName("ann example")
	if !got.LockedUntil.After(time.Now()) || got.Failed != 0 {
		t.Errorf("not locked: %+v", got)
	}
	if has, _ := db.HasSysop(); has {
		t.Error("no sysop yet")
	}
}

func TestUnlockAndDelete(t *testing.T) {
	d, err := Open(filepath.Join(t.TempDir(), "users.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	u := &User{Name: "Ann", Level: 10}
	d.Create(u, "secret12")
	for i := 0; i < 3; i++ {
		d.LoginFailed(u.ID, 3, time.Hour)
	}
	if got, _ := d.ByID(u.ID); got.LockedUntil.IsZero() {
		t.Fatal("not locked")
	}
	d.Unlock(u.ID)
	if got, _ := d.ByID(u.ID); !got.LockedUntil.IsZero() || got.Failed != 0 {
		t.Errorf("still locked: %+v", got)
	}
	if err := d.Delete(u.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := d.ByID(u.ID); err != ErrNotFound {
		t.Errorf("after delete: %v", err)
	}
	if err := d.Delete(u.ID); err != ErrNotFound {
		t.Errorf("twice: %v", err)
	}
}

// A database from before line_editor gets the column, and keeps its users.
func TestAddedColumns(t *testing.T) {
	path := filepath.Join(t.TempDir(), "users.sqlite")
	old, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	old.Exec(strings.Replace(schema, ",\n    line_editor   INTEGER NOT NULL DEFAULT 0", "", 1))
	old.Exec(`INSERT INTO users (name, name_key, password, level, created_at) VALUES ('Ann', 'ann', 'x', 20, 1)`)
	old.Close()
	d, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	u, err := d.ByName("ann")
	if err != nil || u.LineEditor {
		t.Fatalf("%v %+v", err, u)
	}
	u.LineEditor = true
	d.SaveSettings(u)
	if u, _ = d.ByName("ann"); !u.LineEditor {
		t.Error("not saved")
	}
}
