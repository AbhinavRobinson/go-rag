package main

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"
)

type claims struct {
	Sub   string   `json:"sub"`
	Roles []string `json:"roles"`
	Exp   int64    `json:"exp"`
}

var b64 = base64.RawURLEncoding

func sign(secret []byte, payload string) string {
	m := hmac.New(sha256.New, secret)
	m.Write([]byte(payload))
	return b64.EncodeToString(m.Sum(nil))
}

func mintToken(secret []byte, user string, roles []string, ttl time.Duration, now time.Time) (string, error) {
	b, err := json.Marshal(claims{Sub: user, Roles: roles, Exp: now.Add(ttl).Unix()})
	if err != nil {
		return "", err
	}
	payload := b64.EncodeToString(b)
	return payload + "." + sign(secret, payload), nil
}

func verifyToken(secret []byte, token string, now time.Time) (User, error) {
	payload, sig, ok := strings.Cut(token, ".")
	if !ok {
		return User{}, errors.New("malformed token")
	}
	if !hmac.Equal([]byte(sig), []byte(sign(secret, payload))) {
		return User{}, errors.New("bad signature")
	}
	b, err := b64.DecodeString(payload)
	if err != nil {
		return User{}, fmt.Errorf("decode token: %w", err)
	}
	var c claims
	if err := json.Unmarshal(b, &c); err != nil {
		return User{}, fmt.Errorf("parse token: %w", err)
	}
	if now.Unix() >= c.Exp {
		return User{}, errors.New("token expired")
	}
	if c.Sub == "" {
		return User{}, errors.New("token has no subject")
	}
	return User{ID: c.Sub, Roles: c.Roles}, nil
}

func loadSecret() ([]byte, error) {
	s := os.Getenv("RAG_SECRET")
	if len(s) < 32 {
		return nil, errors.New("set RAG_SECRET to at least 32 random characters: export RAG_SECRET=$(openssl rand -hex 32)")
	}
	return []byte(s), nil
}
