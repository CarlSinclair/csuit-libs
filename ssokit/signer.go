package ssokit

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

type Signer struct {
	KID  string
	priv ed25519.PrivateKey
}

func GenerateKey() (kid, privHex string, err error) {
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return "", "", fmt.Errorf("generate signing key: %w", err)
	}
	k, err := RandomToken(9)
	if err != nil {
		return "", "", err
	}
	return k, hex.EncodeToString(priv), nil
}

func NewSigner(kid, privHex string) (*Signer, error) {
	raw, err := hex.DecodeString(privHex)
	if err != nil || len(raw) != ed25519.PrivateKeySize {
		return nil, fmt.Errorf("signing key %q is not a valid ed25519 private key", kid)
	}
	return &Signer{KID: kid, priv: ed25519.PrivateKey(raw)}, nil
}

func (s *Signer) Public() ed25519.PublicKey { return s.priv.Public().(ed25519.PublicKey) }

func (s *Signer) Sign(c Claims) (string, error) {
	tok := jwt.NewWithClaims(jwt.SigningMethodEdDSA, c)
	tok.Header["kid"] = s.KID
	out, err := tok.SignedString(s.priv)
	if err != nil {
		return "", fmt.Errorf("sign identity token: %w", err)
	}
	return out, nil
}

type jwk struct {
	Kty string `json:"kty"`
	Crv string `json:"crv"`
	Alg string `json:"alg"`
	Use string `json:"use"`
	Kid string `json:"kid"`
	X   string `json:"x"`
}

func JWKS(keys map[string]ed25519.PublicKey) ([]byte, error) {
	doc := struct {
		Keys []jwk `json:"keys"`
	}{Keys: []jwk{}}
	for kid, pub := range keys {
		doc.Keys = append(doc.Keys, jwk{Kty: "OKP", Crv: "Ed25519", Alg: "EdDSA", Use: "sig", Kid: kid, X: base64.RawURLEncoding.EncodeToString(pub)})
	}
	return json.Marshal(doc)
}

func PublicFromHex(privHex string) (ed25519.PublicKey, error) {
	s, err := NewSigner("", privHex)
	if err != nil {
		return nil, err
	}
	return s.Public(), nil
}

func NewClaims(issuer, audience, subject string, ttl time.Duration) Claims {
	now := time.Now()
	return Claims{RegisteredClaims: jwt.RegisteredClaims{
		Issuer:    issuer,
		Subject:   subject,
		Audience:  jwt.ClaimStrings{audience},
		IssuedAt:  jwt.NewNumericDate(now),
		NotBefore: jwt.NewNumericDate(now),
		ExpiresAt: jwt.NewNumericDate(now.Add(ttl)),
	}}
}
