package service_test

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"testing"

	"github.com/fxamacker/cbor/v2"
)

// authenticator is a software WebAuthn authenticator (ES256, "none" attestation): the browser's
// and the security key's side of both ceremonies, with a knob for each thing the server must refuse.
type authenticator struct {
	priv           *ecdsa.PrivateKey
	credID, handle []byte
	count          uint32
	origin, rpID   string
	uv, be, bs     bool   // the flags it reports; uv=false is a key that did not verify the user
	handleOverride []byte // answer this user handle instead of the registered one
	noCount        bool   // a key with no counter: its assertions can be replayed unless the server stops it
}

func newAuthenticator(t *testing.T, origin, rpID string) *authenticator {
	t.Helper()
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	id := make([]byte, 32)
	_, _ = rand.Read(id)
	return &authenticator{priv: priv, credID: id, origin: origin, rpID: rpID, uv: true, be: true, bs: true}
}

var b64 = base64.RawURLEncoding

func (a *authenticator) flags(extra byte) byte {
	f := 0x01 | extra // user present
	for bit, on := range map[byte]bool{0x04: a.uv, 0x08: a.be, 0x10: a.bs} {
		if on {
			f |= bit
		}
	}
	return f
}

// authData is rpIdHash, flags, counter and, at registration, the attested credential.
func (a *authenticator) authData(rpID string, attested bool) []byte {
	h := sha256.Sum256([]byte(rpID))
	extra := byte(0)
	if attested {
		extra = 0x40
	}
	out := binary.BigEndian.AppendUint32(append(h[:], a.flags(extra)), a.count)
	if !attested {
		return out
	}
	enc, _ := cbor.CTAP2EncOptions().EncMode()
	pub, _ := a.priv.PublicKey.Bytes()                                                   // 0x04, X, Y
	cose, _ := enc.Marshal(map[int]any{1: 2, 3: -7, -1: 1, -2: pub[1:33], -3: pub[33:]}) // COSE_Key: EC2, ES256, P-256
	out = append(out, make([]byte, 16)...)                                               // AAGUID
	out = binary.BigEndian.AppendUint16(out, uint16(len(a.credID)))                      // #nosec G115 -- 32 bytes
	return append(append(out, a.credID...), cose...)
}

func (a *authenticator) clientData(typ string, options []byte) []byte {
	var o struct {
		PublicKey struct{ Challenge string }
	}
	_ = json.Unmarshal(options, &o)
	b, _ := json.Marshal(map[string]any{"type": typ, "challenge": o.PublicKey.Challenge, "origin": a.origin})
	return b
}

// create answers the creation options of BeginRegistration with a RegistrationResponseJSON.
func (a *authenticator) create(options []byte) []byte {
	var o struct {
		PublicKey struct{ User struct{ ID string } }
	}
	_ = json.Unmarshal(options, &o)
	a.handle, _ = b64.DecodeString(o.PublicKey.User.ID)
	enc, _ := cbor.CTAP2EncOptions().EncMode()
	att, _ := enc.Marshal(map[string]any{"fmt": "none", "attStmt": map[string]any{}, "authData": a.authData(a.rpID, true)})
	out, _ := json.Marshal(map[string]any{"id": b64.EncodeToString(a.credID), "rawId": b64.EncodeToString(a.credID), "type": "public-key",
		"response": map[string]any{"clientDataJSON": b64.EncodeToString(a.clientData("webauthn.create", options)), "attestationObject": b64.EncodeToString(att)}})
	return out
}

// get answers the request options of BeginLogin with an AuthenticationResponseJSON, counting one use.
func (a *authenticator) get(options []byte) []byte {
	if !a.noCount {
		a.count++
	}
	return a.sign(options, a.rpID)
}

// sign is get for an rpID of the caller's choosing, without counting.
func (a *authenticator) sign(options []byte, rpID string) []byte {
	cd := a.clientData("webauthn.get", options)
	data := a.authData(rpID, false)
	cdHash := sha256.Sum256(cd)
	digest := sha256.Sum256(append(append([]byte{}, data...), cdHash[:]...))
	sig, _ := ecdsa.SignASN1(rand.Reader, a.priv, digest[:])
	handle := a.handle
	if a.handleOverride != nil {
		handle = a.handleOverride
	}
	out, _ := json.Marshal(map[string]any{"id": b64.EncodeToString(a.credID), "rawId": b64.EncodeToString(a.credID), "type": "public-key",
		"response": map[string]any{"clientDataJSON": b64.EncodeToString(cd), "authenticatorData": b64.EncodeToString(data),
			"signature": b64.EncodeToString(sig), "userHandle": b64.EncodeToString(handle)}})
	return out
}
