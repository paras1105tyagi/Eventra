package auth

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func TestHashPasswordAndVerify(t *testing.T) {
	hash, err := HashPassword("correct horse battery staple")
	if err != nil {
		t.Fatalf("HashPassword() returned error: %v", err)
	}

	if !strings.HasPrefix(hash, "$argon2id$v=19$m=19456,t=2,p=1$") {
		t.Errorf("hash = %q, want argon2id format with default parameters", hash)
	}

	ok, err := VerifyPassword("correct horse battery staple", hash)
	if err != nil {
		t.Fatalf("VerifyPassword() returned error: %v", err)
	}
	if !ok {
		t.Error("VerifyPassword() = false for the correct password, want true")
	}

	ok, err = VerifyPassword("wrong password", hash)
	if err != nil {
		t.Fatalf("VerifyPassword() returned error: %v", err)
	}
	if ok {
		t.Error("VerifyPassword() = true for a wrong password, want false")
	}
}

func TestHashPasswordUsesUniqueSalt(t *testing.T) {
	first, err := HashPassword("same password")
	if err != nil {
		t.Fatalf("HashPassword() returned error: %v", err)
	}
	second, err := HashPassword("same password")
	if err != nil {
		t.Fatalf("HashPassword() returned error: %v", err)
	}

	if first == second {
		t.Error("two hashes of the same password are identical, want different salts")
	}
}

func TestVerifyPasswordRejectsMalformedHash(t *testing.T) {
	tests := []struct {
		name string
		hash string
	}{
		{name: "empty", hash: ""},
		{name: "plain text", hash: "not-a-hash"},
		{name: "wrong algorithm", hash: "$bcrypt$v=19$m=19456,t=2,p=1$c2FsdA$a2V5"},
		{name: "wrong version", hash: "$argon2id$v=16$m=19456,t=2,p=1$c2FsdA$a2V5"},
		{name: "bad parameters", hash: "$argon2id$v=19$m=x,t=2,p=1$c2FsdA$a2V5"},
		{name: "bad salt encoding", hash: "$argon2id$v=19$m=19456,t=2,p=1$!!!$a2V5"},
		{name: "empty key", hash: "$argon2id$v=19$m=19456,t=2,p=1$c2FsdA$"},
		{name: "zero parallelism", hash: "$argon2id$v=19$m=19456,t=2,p=0$c2FsdA$a2V5"},
		{name: "zero memory", hash: "$argon2id$v=19$m=0,t=2,p=1$c2FsdA$a2V5"},
		{name: "zero iterations", hash: "$argon2id$v=19$m=19456,t=0,p=1$c2FsdA$a2V5"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := VerifyPassword("password", tc.hash)
			if !errors.Is(err, ErrInvalidHash) {
				t.Errorf("error = %v, want ErrInvalidHash", err)
			}
		})
	}
}

func TestPasswordHashingIsLimited(t *testing.T) {
	for range cap(hashSlots) {
		hashSlots <- struct{}{}
	}

	done := make(chan error, 1)
	go func() {
		_, err := HashPassword("correct horse battery staple")
		done <- err
	}()

	select {
	case <-done:
		t.Error("hashing ran while every slot was busy, want it to wait")
	case <-time.After(100 * time.Millisecond):
	}

	for range cap(hashSlots) {
		<-hashSlots
	}
	if err := <-done; err != nil {
		t.Errorf("HashPassword() returned error after a slot was free: %v", err)
	}
	if len(hashSlots) != 0 {
		t.Errorf("%d slots still held, want 0", len(hashSlots))
	}
}
