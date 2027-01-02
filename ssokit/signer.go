package ssokit

import (
	"crypto/mldsa"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

// Alg is the only signature algorithm of identity tokens (ML-DSA-87, FIPS 204).
const Alg = "ML-DSA-87"

type signingMethod struct{}

func init() {
	jwt.RegisterSigningMethod(Alg, func() jwt.SigningMethod { return signingMethod{} })
}

func (signingMethod) Alg() string { return Alg }

func (signingMethod) Sign(signing string, key any) ([]byte, error) {
	k, ok := key.(*mldsa.PrivateKey)
	if !ok {
		return nil, jwt.ErrInvalidKeyType
	}
	return k.Sign(nil, []byte(signing), &mldsa.Options{})
}

func (signingMethod) Verify(signing string, sig []byte, key any) error {
	k, ok := key.(*mldsa.PublicKey)
	if !ok {
		return jwt.ErrInvalidKeyType
	}
	if err := mldsa.Verify(k, []byte(signing), sig, nil); err != nil {
		return fmt.Errorf("%w: %v", jwt.ErrTokenSignatureInvalid, err)
	}
	return nil
}

type Signer struct {
	KID  string
	priv *mldsa.PrivateKey
}

func GenerateKey() (kid, privHex string, err error) {
	priv, err := mldsa.GenerateKey(mldsa.MLDSA87())
	if err != nil {
		return "", "", fmt.Errorf("generate signing key: %w", err)
	}
	k, err := RandomToken(9)
	if err != nil {
		return "", "", err
	}
	return k, hex.EncodeToString(priv.Bytes()), nil
}

func NewSigner(kid, privHex string) (*Signer, error) {
	raw, err := hex.DecodeString(privHex)
	if err != nil {
		return nil, fmt.Errorf("signing key %q is not hex", kid)
	}
	priv, err := mldsa.NewPrivateKey(mldsa.MLDSA87(), raw)
	if err != nil {
		return nil, fmt.Errorf("signing key %q is not a valid %s private key: %w", kid, Alg, err)
	}
	return &Signer{KID: kid, priv: priv}, nil
}

func (s *Signer) Public() *mldsa.PublicKey { return s.priv.PublicKey() }

func (s *Signer) Sign(c Claims) (string, error) {
	tok := jwt.NewWithClaims(signingMethod{}, c)
	tok.Header["kid"] = s.KID
	out, err := tok.SignedString(s.priv)
	if err != nil {
		return "", fmt.Errorf("sign identity token: %w", err)
	}
	return out, nil
}

type jwk struct {
	Kty string `json:"kty"`
	Alg string `json:"alg"`
	Use string `json:"use"`
	Kid string `json:"kid"`
	Pub string `json:"pub"`
}

func JWKS(keys map[string]*mldsa.PublicKey) ([]byte, error) {
	doc := struct {
		Keys []jwk `json:"keys"`
	}{Keys: []jwk{}}
	for kid, pub := range keys {
		doc.Keys = append(doc.Keys, jwk{Kty: "AKP", Alg: Alg, Use: "sig", Kid: kid, Pub: base64.RawURLEncoding.EncodeToString(pub.Bytes())})
	}
	return json.Marshal(doc)
}

func PublicFromHex(privHex string) (*mldsa.PublicKey, error) {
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
