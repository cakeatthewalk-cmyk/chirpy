package auth

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/alexedwards/argon2id"
	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
)

func HashPassword(password string) (string, error) {
	hashed, err := argon2id.CreateHash(password, argon2id.DefaultParams)
	if err != nil {
		return "", err
	}
	return hashed, nil
}

func CheckPasswordHash(password, hash string) (bool, error) {
	check, err := argon2id.ComparePasswordAndHash(password, hash)
	if err != nil {
		return false, err
	}
	return check, nil
}

func MakeJWT(userID uuid.UUID, tokenSecret string, expiresIn time.Duration) (string, error) {
	token := jwt.NewWithClaims(
		jwt.SigningMethodHS256,
		jwt.RegisteredClaims{
			Issuer:    "chirpy-access",
			IssuedAt:  jwt.NewNumericDate(time.Now().UTC()),
			ExpiresAt: jwt.NewNumericDate(time.Now().Add(expiresIn).UTC()),
			Subject:   userID.String(),
		},
	)
	ss, err := token.SignedString([]byte(tokenSecret))
	if err != nil {
		return "", err
	}
	return ss, nil
}

func ValidateJWT(tokenString, tokenSecret string) (uuid.UUID, error) {
	claims := jwt.RegisteredClaims{}
	toto, err := jwt.ParseWithClaims(tokenString, &claims, func(token *jwt.Token) (interface{}, error) { return []byte(tokenSecret), nil })
	if err != nil {
		return uuid.UUID{}, err
	}
	id, err := toto.Claims.GetSubject()
	if err != nil {
		return uuid.UUID{}, err
	}
	u, err := uuid.Parse(id)
	if err != nil {
		return uuid.UUID{}, err
	}

	return u, nil
}

func GetBearerToken(headers http.Header) (string, error) {
	BearerToken := headers.Get("Authorization")

	if BearerToken == "" || len(BearerToken) <= 7 {
		return "", fmt.Errorf("The authorization header does not exist or is not long enough!!")
	}
	BearerToken = BearerToken[7:]

	BearerToken = strings.TrimSpace(BearerToken)

	return BearerToken, nil
}

func MakeRefreshToken() string {
	randomData := make([]byte, 32)
	rand.Read(randomData)

	encoded := hex.EncodeToString(randomData)
	return encoded
}

func GetAPIKey(headers http.Header) (string, error) {
	APIKey := headers.Get("Authorization")

	if APIKey == "" || len(APIKey) <= 7 {
		return "", fmt.Errorf("The authorization header does not exist or is not long enough!!")
	}
	APIKey = APIKey[7:]

	APIKey = strings.TrimSpace(APIKey)

	return APIKey, nil
}
