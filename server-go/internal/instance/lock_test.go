package instance

import "testing"

func TestDataDirectoryCannotBeOpenedByTwoInstances(t *testing.T) {
	dir := t.TempDir()
	unlock, e := Lock(dir)
	if e != nil {
		t.Fatal(e)
	}
	if release, e := Lock(dir); e == nil {
		release()
		t.Fatal("second instance obtained lock")
	}
	if e = unlock(); e != nil {
		t.Fatal(e)
	}
	release, e := Lock(dir)
	if e != nil {
		t.Fatal("lock not released", e)
	}
	release()
}
