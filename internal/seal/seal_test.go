package seal

import "testing"

func TestSeal(t *testing.T) {
	box, err := New("secret")
	if err != nil {
		t.Fatal(err)
	}
	other, _ := New("another")

	sealed := box.Seal("a", []byte("text"))
	if got, err := box.Open("a", sealed); err != nil || string(got) != "text" {
		t.Fatalf("%q %v", got, err)
	}
	if sealed == box.Seal("a", []byte("text")) {
		t.Fatal("the same text can be recognized")
	}
	if _, err := box.Open("b", sealed); err == nil {
		t.Fatal("opened for another purpose")
	}
	if _, err := other.Open("a", sealed); err == nil {
		t.Fatal("opened with another key")
	}
	if _, err := box.Open("a", "x"); err == nil {
		t.Fatal("opened nonsense")
	}
	if _, err := New(""); err == nil {
		t.Fatal("no key")
	}
}
