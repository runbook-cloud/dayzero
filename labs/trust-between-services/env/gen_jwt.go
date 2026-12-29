//go:build ignore

package main

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"math/big"
	"os"
	"path/filepath"
	"time"
)

func b64url(b []byte) string {
	return base64.RawURLEncoding.EncodeToString(b)
}

func signRS256(key *rsa.PrivateKey, header, payload map[string]any) (string, error) {
	hb, err := json.Marshal(header)
	if err != nil {
		return "", err
	}
	pb, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	signingInput := b64url(hb) + "." + b64url(pb)
	sum := sha256.Sum256([]byte(signingInput))
	sig, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, sum[:])
	if err != nil {
		return "", err
	}
	return signingInput + "." + b64url(sig), nil
}

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintf(os.Stderr, "usage: gen_jwt.go <output-dir>\n")
		os.Exit(2)
	}
	outDir := os.Args[1]

	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		fmt.Fprintf(os.Stderr, "generate key: %v\n", err)
		os.Exit(1)
	}

	kid := "ledger-key-1"
	nBytes := key.PublicKey.N.Bytes()
	eBytes := big.NewInt(int64(key.PublicKey.E)).Bytes()

	jwks := map[string]any{
		"keys": []map[string]any{
			{
				"kty": "RSA",
				"alg": "RS256",
				"use": "sig",
				"kid": kid,
				"n":   b64url(nBytes),
				"e":   b64url(eBytes),
			},
		},
	}
	jwksBytes, err := json.MarshalIndent(jwks, "", "  ")
	if err != nil {
		fmt.Fprintf(os.Stderr, "marshal jwks: %v\n", err)
		os.Exit(1)
	}
	if err := os.WriteFile(filepath.Join(outDir, "jwks.json"), jwksBytes, 0o600); err != nil {
		fmt.Fprintf(os.Stderr, "write jwks.json: %v\n", err)
		os.Exit(1)
	}

	now := time.Now().Unix()
	header := map[string]any{"alg": "RS256", "typ": "JWT", "kid": kid}
	payload := map[string]any{
		"iss": "https://auth.ledger.example",
		"sub": "phoenix-checkout-client",
		"iat": now,
		"exp": now + 86400,
	}
	validJWT, err := signRS256(key, header, payload)
	if err != nil {
		fmt.Fprintf(os.Stderr, "sign valid jwt: %v\n", err)
		os.Exit(1)
	}
	if err := os.WriteFile(filepath.Join(outDir, "valid.jwt"), []byte(validJWT+"\n"), 0o600); err != nil {
		fmt.Fprintf(os.Stderr, "write valid.jwt: %v\n", err)
		os.Exit(1)
	}

	// Produce a structurally valid JWT signed by a different key so signature verification fails.
	wrongKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		fmt.Fprintf(os.Stderr, "generate wrong key: %v\n", err)
		os.Exit(1)
	}
	invalidJWT, err := signRS256(wrongKey, header, payload)
	if err != nil {
		fmt.Fprintf(os.Stderr, "sign invalid jwt: %v\n", err)
		os.Exit(1)
	}
	if err := os.WriteFile(filepath.Join(outDir, "invalid.jwt"), []byte(invalidJWT+"\n"), 0o600); err != nil {
		fmt.Fprintf(os.Stderr, "write invalid.jwt: %v\n", err)
		os.Exit(1)
	}
}
