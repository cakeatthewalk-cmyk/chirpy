package auth

import (
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestValid(t *testing.T) {
	userID := uuid.New()
	secret := "the-secret"

	result, err := MakeJWT(userID, secret, time.Second*10)

	if err != nil {
		t.Fatalf("makejwt fucked up: %v", err)
	}

	otherResult, err := ValidateJWT(result, secret)

	if err != nil {
		t.Fatalf("validatejwt fucked up: %v", err)
	}

	if otherResult != userID {
		t.Errorf("get fucked")
	}
}
