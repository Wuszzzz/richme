package ledger

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"io"
	"math/big"
	"net/http"
	"strings"
	"testing"
	"time"

	webpush "github.com/SherClockHolmes/webpush-go"
)

type pushRoundTripper func(*http.Request) (*http.Response, error)

func (f pushRoundTripper) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// Decode using receiver-side ECDH and an independent HKDF expansion.
func receiverPushKey(secret, salt, info []byte, size int) []byte {
	extract := hmac.New(sha256.New, salt)
	extract.Write(secret)
	expand := hmac.New(sha256.New, extract.Sum(nil))
	expand.Write(info)
	expand.Write([]byte{1})
	return expand.Sum(nil)[:size]
}
func TestWebPushTransportEncryptsPayloadAndSignsVAPID(t *testing.T) {
	receiver, e := ecdh.P256().GenerateKey(rand.Reader)
	if e != nil {
		t.Fatal(e)
	}
	auth := make([]byte, 16)
	if _, e = rand.Read(auth); e != nil {
		t.Fatal(e)
	}
	private, public, e := webpush.GenerateVAPIDKeys()
	if e != nil {
		t.Fatal(e)
	}
	sub := webpush.Subscription{Endpoint: "https://fcm.googleapis.com/fcm/send/synthetic-wire-only", Keys: webpush.Keys{Auth: base64.RawURLEncoding.EncodeToString(auth), P256dh: base64.RawURLEncoding.EncodeToString(receiver.PublicKey().Bytes())}}
	payload := genericPushPayload(strings.Repeat("a", 32), "synthetic-user", false)
	calls := 0
	client := &http.Client{Transport: pushRoundTripper(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.Method != "POST" || r.URL.String() != sub.Endpoint || r.Header.Get("Content-Encoding") != "aes128gcm" || r.Header.Get("TTL") != "86400" || r.Header.Get("Topic") == "" {
			t.Fatal("invalid web push request headers")
		}
		wire, e := io.ReadAll(r.Body)
		if e != nil {
			t.Fatal(e)
		}
		if bytes.Contains(wire, payload) || len(wire) < 87 || wire[20] != 65 || binary.BigEndian.Uint32(wire[16:20]) != 4096 {
			t.Fatal("invalid ciphertext framing")
		}
		sender, e := ecdh.P256().NewPublicKey(wire[21:86])
		if e != nil {
			t.Fatal(e)
		}
		shared, e := receiver.ECDH(sender)
		if e != nil {
			t.Fatal(e)
		}
		info := append([]byte("WebPush: info\x00"), receiver.PublicKey().Bytes()...)
		info = append(info, sender.Bytes()...)
		ikm := receiverPushKey(shared, auth, info, 32)
		key := receiverPushKey(ikm, wire[:16], []byte("Content-Encoding: aes128gcm\x00"), 16)
		nonce := receiverPushKey(ikm, wire[:16], []byte("Content-Encoding: nonce\x00"), 12)
		block, e := aes.NewCipher(key)
		if e != nil {
			t.Fatal(e)
		}
		gcm, e := cipher.NewGCM(block)
		if e != nil {
			t.Fatal(e)
		}
		plain, e := gcm.Open(nil, nonce, wire[86:], nil)
		if e != nil {
			t.Fatal("receiver cannot decrypt", e)
		}
		plain = bytes.TrimRight(plain, "\x00")
		if len(plain) < 1 || plain[len(plain)-1] != 2 || !bytes.Equal(plain[:len(plain)-1], payload) {
			t.Fatal("notification payload changed")
		}
		header := strings.TrimPrefix(r.Header.Get("Authorization"), "vapid t=")
		parts := strings.Split(header, ", k=")
		if len(parts) != 2 || parts[1] != public {
			t.Fatal("VAPID public key missing")
		}
		token := strings.Split(parts[0], ".")
		if len(token) != 3 {
			t.Fatal("invalid VAPID JWT")
		}
		claimsJSON, e := base64.RawURLEncoding.DecodeString(token[1])
		if e != nil {
			t.Fatal(e)
		}
		var claims map[string]any
		if e = json.Unmarshal(claimsJSON, &claims); e != nil {
			t.Fatal(e)
		}
		if claims["aud"] != "https://fcm.googleapis.com" || claims["sub"] != "https://richme.example.test" || claims["exp"].(float64) < float64(time.Now().Add(11*time.Hour).Unix()) || claims["exp"].(float64) > float64(time.Now().Add(24*time.Hour).Unix()) {
			t.Fatal("VAPID claims invalid", claims)
		}
		signature, e := base64.RawURLEncoding.DecodeString(token[2])
		if e != nil || len(signature) != 64 {
			t.Fatal("VAPID signature invalid")
		}
		pub, e := base64.RawURLEncoding.DecodeString(public)
		if e != nil {
			t.Fatal(e)
		}
		x, y := elliptic.Unmarshal(elliptic.P256(), pub)
		hashed := sha256.Sum256([]byte(token[0] + "." + token[1]))
		if !ecdsa.Verify(&ecdsa.PublicKey{Curve: elliptic.P256(), X: x, Y: y}, hashed[:], new(big.Int).SetBytes(signature[:32]), new(big.Int).SetBytes(signature[32:])) {
			t.Fatal("VAPID signature verification failed")
		}
		return &http.Response{StatusCode: 201, Body: io.NopCloser(strings.NewReader("")), Header: make(http.Header)}, nil
	})}
	status, e := (standardPushTransport{client: client}).Send(context.Background(), sub, payload, pushKeys{Public: public, Private: private, Subject: "https://richme.example.test"})
	if e != nil || status != 201 || calls != 1 {
		t.Fatal(status, e, calls)
	}
}
