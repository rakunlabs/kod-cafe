// Package ticket signs who may open or join a room. kod-server checks the
// signature, see docs/protocol.md in the kod repository.
package ticket

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// TTL is how long a ticket holds. It is only needed to connect.
const TTL = time.Minute

var encoding = base64.RawURLEncoding

// Claims is what a ticket says.
type Claims struct {
	Issuer   string `json:"iss"`
	Audience string `json:"aud"`
	Subject  string `json:"sub"`
	Name     string `json:"name"`
	Expires  int64  `json:"exp"`
	Room     string `json:"room"`
	Role     string `json:"role"`
	// Anyone lets guests without a ticket in. Only for the owner.
	Anyone bool `json:"anyone,omitempty"`
}

// Signer signs tickets.
type Signer struct {
	key ed25519.PrivateKey
}

// NewKey returns a new private key as text.
func NewKey() (string, error) {
	seed := make([]byte, ed25519.SeedSize)
	if _, err := rand.Read(seed); err != nil {
		return "", fmt.Errorf("new key; %w", err)
	}

	return encoding.EncodeToString(seed), nil
}

// New reads a private key from NewKey.
func New(key string) (*Signer, error) {
	seed, err := encoding.DecodeString(key)
	if err != nil || len(seed) != ed25519.SeedSize {
		// The key itself must not end up in a log.
		return nil, errors.New("the ticket key is not one from `kod-cafe key`")
	}

	return &Signer{key: ed25519.NewKeyFromSeed(seed)}, nil
}

// Public is the key for `kod-server --key`.
func (s *Signer) Public() string {
	public, _ := s.key.Public().(ed25519.PublicKey)

	return encoding.EncodeToString(public)
}

// Sign returns a ticket that holds for TTL from now.
func (s *Signer) Sign(claims Claims, now time.Time) (string, error) {
	claims.Expires = now.Add(TTL).Unix()

	body, err := json.Marshal(claims)
	if err != nil {
		return "", fmt.Errorf("encode ticket; %w", err)
	}

	signed := encoding.EncodeToString([]byte(`{"alg":"EdDSA","typ":"JWT"}`)) + "." + encoding.EncodeToString(body)

	return signed + "." + encoding.EncodeToString(ed25519.Sign(s.key, []byte(signed))), nil
}
