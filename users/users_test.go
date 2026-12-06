package users

import (
	"path/filepath"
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
	if !db.CheckPassword(u.ID, "secret12") || db.CheckPassword(u.ID, "nope") {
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
