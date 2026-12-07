package domain

import "testing"

func TestValidABNKnown(t *testing.T) {
	if !ValidABN("51 824 753 556") {
		t.Fatal("expected classic demo ABN to be valid")
	}
	if !ValidABN("51824753556") {
		t.Fatal("normalised form")
	}
	if ValidABN("123") {
		t.Fatal("too short")
	}
	if ValidABN("00 000 000 000") {
		t.Fatal("should fail checksum")
	}
	// 00000000019 satisfies the weighted sum if the leading zero is decremented
	// to -1, but the ABR does not issue an ABN that starts with 0.
	if ValidABN("00000000019") {
		t.Fatal("leading zero is not a valid ABN")
	}
}
