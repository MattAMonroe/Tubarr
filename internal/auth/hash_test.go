package auth

import "testing"

func TestHashVerifyRoundTrip(t *testing.T) {
	hash, err := HashPassword("correct horse battery staple")
	if err != nil {
		t.Fatalf("hash: %v", err)
	}
	if !VerifyPassword(hash, "correct horse battery staple") {
		t.Error("verify failed for correct password")
	}
	if VerifyPassword(hash, "wrong password") {
		t.Error("verify succeeded for wrong password")
	}
}

func TestHashSalted(t *testing.T) {
	a, _ := HashPassword("same")
	b, _ := HashPassword("same")
	if a == b {
		t.Error("hashes for identical passwords must differ (salt)")
	}
	if !VerifyPassword(a, "same") || !VerifyPassword(b, "same") {
		t.Error("both hashes should verify")
	}
}

func TestVerifyMalformed(t *testing.T) {
	for _, bad := range []string{
		"",
		"garbage",
		"$tubargon2$v=1$t=1$m=65536$p=4$!!!$!!!",
		"$argon2id$v=19$m=65536,t=1,p=4$c2FsdA$a2V5",
	} {
		if VerifyPassword(bad, "x") {
			t.Errorf("verify accepted malformed hash %q", bad)
		}
	}
}
