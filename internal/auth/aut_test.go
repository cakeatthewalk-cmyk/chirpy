package auth

import (
	"net/http"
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

func TestGetBearerToken(t *testing.T) {
	hdrs := http.Header{}
	hdrs.Set("Authorization", "Bearer itsasecret")

	BearerToken, err := GetBearerToken(hdrs)

	if err != nil {
		t.Fatalf("GetBearerToken did not work: %v", err)
	}

	if BearerToken != "itsasecret" {
		t.Errorf("The token was wrong")
	}
}
