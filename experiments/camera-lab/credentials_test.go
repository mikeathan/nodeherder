package main

import (
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"testing"
)

func TestCredentialsRoundTrip(t *testing.T) {
	creds := plainCredentials{User: "camera-user", Password: "camera-pass", WebUser: "lab", WebPassword: "web-pass"}
	data, err := encryptCredentials(creds, "correct horse battery staple")
	if err != nil {
		t.Fatalf("encrypt: %v", err)
	}
	got, err := decryptCredentials(data, "correct horse battery staple")
	if err != nil {
		t.Fatalf("decrypt: %v", err)
	}
	if got != creds {
		t.Fatalf("unexpected credentials: %+v", got)
	}
	if _, err := decryptCredentials(data, "wrong passphrase"); err == nil {
		t.Fatal("expected wrong passphrase to fail")
	}
}

func TestCredentialsRequireWebLogin(t *testing.T) {
	creds := plainCredentials{User: "camera-user", Password: "camera-pass"}
	if _, err := encryptCredentials(creds, "passphrase"); err == nil {
		t.Fatal("expected missing web login to fail")
	}
}

func TestCredentialsTamperRejected(t *testing.T) {
	creds := plainCredentials{User: "camera-user", Password: "camera-pass", WebUser: "lab", WebPassword: "web-pass"}
	data, err := encryptCredentials(creds, "passphrase")
	if err != nil {
		t.Fatalf("encrypt: %v", err)
	}
	var envelope encryptedCredentials
	if err := json.Unmarshal(data, &envelope); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	ciphertext, err := base64.StdEncoding.DecodeString(envelope.Ciphertext)
	if err != nil {
		t.Fatalf("decode ciphertext: %v", err)
	}
	ciphertext[len(ciphertext)-1] ^= 0xff
	envelope.Ciphertext = base64.StdEncoding.EncodeToString(ciphertext)
	tampered, err := json.Marshal(envelope)
	if err != nil {
		t.Fatalf("marshal tampered: %v", err)
	}
	if _, err := decryptCredentials(tampered, "passphrase"); err == nil {
		t.Fatal("expected tampered ciphertext to fail")
	}
}

func TestPBKDF2SHA256Vector(t *testing.T) {
	got := hex.EncodeToString(pbkdf2SHA256([]byte("passwd"), []byte("salt"), 1, 64))
	want := "55ac046e56e3089fec1691c22544b605f94185216dde0465e68b9d57c20dacbc49ca9cccf179b645991664b39d77ef317c71b845b1e30bd509112041d3a19783"
	if got != want {
		t.Fatalf("unexpected PBKDF2 output:\n got %s\nwant %s", got, want)
	}
}
