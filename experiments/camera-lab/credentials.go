package main

import (
	"bufio"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

const (
	credentialsVersion = 1
	credentialsKDF     = "pbkdf2-sha256"
	credentialsAAD     = "camera-lab-credentials-v1"
	credentialsIters   = 210000
)

type encryptedCredentials struct {
	Version    int    `json:"version"`
	KDF        string `json:"kdf"`
	Iterations int    `json:"iterations"`
	Salt       string `json:"salt"`
	Nonce      string `json:"nonce"`
	Ciphertext string `json:"ciphertext"`
}

type plainCredentials struct {
	User        string `json:"user"`
	Password    string `json:"password"`
	WebUser     string `json:"webUser"`
	WebPassword string `json:"webPassword"`
}

func credentialsPath() string {
	return envOrDefault("CAMERA_CREDENTIALS_FILE", ".credentials.enc")
}

func plaintextAllowed() bool {
	value := strings.ToLower(strings.TrimSpace(os.Getenv("CAMERA_ALLOW_PLAINTEXT")))
	return value == "1" || value == "true" || value == "yes"
}

func encryptCredentials(creds plainCredentials, passphrase string) ([]byte, error) {
	if creds.User == "" || creds.Password == "" {
		return nil, errors.New("camera user and password must not be empty")
	}
	if creds.WebUser == "" || creds.WebPassword == "" {
		return nil, errors.New("web login user and password must not be empty")
	}
	if passphrase == "" {
		return nil, errors.New("passphrase must not be empty")
	}
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return nil, err
	}
	nonce := make([]byte, 12)
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	key := pbkdf2SHA256([]byte(passphrase), salt, credentialsIters, 32)
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	plain, err := json.Marshal(creds)
	if err != nil {
		return nil, err
	}
	ciphertext := gcm.Seal(nil, nonce, plain, []byte(credentialsAAD))
	encoded, err := json.Marshal(encryptedCredentials{
		Version:    credentialsVersion,
		KDF:        credentialsKDF,
		Iterations: credentialsIters,
		Salt:       base64.StdEncoding.EncodeToString(salt),
		Nonce:      base64.StdEncoding.EncodeToString(nonce),
		Ciphertext: base64.StdEncoding.EncodeToString(ciphertext),
	})
	if err != nil {
		return nil, err
	}
	return append(encoded, '\n'), nil
}

func decryptCredentials(data []byte, passphrase string) (plainCredentials, error) {
	if passphrase == "" {
		return plainCredentials{}, errors.New("passphrase must not be empty")
	}
	var encrypted encryptedCredentials
	if err := json.Unmarshal(data, &encrypted); err != nil {
		return plainCredentials{}, errors.New("credential file is not valid")
	}
	if encrypted.Version != credentialsVersion || encrypted.KDF != credentialsKDF || encrypted.Iterations <= 0 {
		return plainCredentials{}, errors.New("unsupported credential file format")
	}
	salt, err := base64.StdEncoding.DecodeString(encrypted.Salt)
	if err != nil {
		return plainCredentials{}, errors.New("credential file has invalid salt")
	}
	nonce, err := base64.StdEncoding.DecodeString(encrypted.Nonce)
	if err != nil {
		return plainCredentials{}, errors.New("credential file has invalid nonce")
	}
	ciphertext, err := base64.StdEncoding.DecodeString(encrypted.Ciphertext)
	if err != nil {
		return plainCredentials{}, errors.New("credential file has invalid ciphertext")
	}
	key := pbkdf2SHA256([]byte(passphrase), salt, encrypted.Iterations, 32)
	block, err := aes.NewCipher(key)
	if err != nil {
		return plainCredentials{}, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return plainCredentials{}, err
	}
	plain, err := gcm.Open(nil, nonce, ciphertext, []byte(credentialsAAD))
	if err != nil {
		return plainCredentials{}, errors.New("wrong passphrase or corrupted credential file")
	}
	var creds plainCredentials
	if err := json.Unmarshal(plain, &creds); err != nil {
		return plainCredentials{}, errors.New("credential contents are invalid")
	}
	if creds.User == "" || creds.Password == "" {
		return plainCredentials{}, errors.New("credential contents are incomplete")
	}
	if creds.WebUser == "" || creds.WebPassword == "" {
		return plainCredentials{}, errors.New("credential file has no web login; run 'go run . encrypt' to update it")
	}
	return creds, nil
}

func writeEncryptedCredentials(path string, creds plainCredentials, passphrase string) error {
	data, err := encryptCredentials(creds, passphrase)
	if err != nil {
		return err
	}
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, ".credentials-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpName, path)
}

func readEncryptedCredentials(path string) (plainCredentials, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return plainCredentials{}, err
	}
	passphrase := os.Getenv("CAMERA_LAB_PASSPHRASE")
	if file := os.Getenv("CAMERA_LAB_PASSPHRASE_FILE"); passphrase == "" && file != "" {
		raw, err := os.ReadFile(file)
		if err != nil {
			return plainCredentials{}, fmt.Errorf("read passphrase file: %w", err)
		}
		passphrase = strings.TrimRight(string(raw), "\r\n")
	}
	if passphrase == "" {
		var err error
		passphrase, err = readSecret(bufio.NewReader(os.Stdin), "Credential passphrase: ")
		if err != nil {
			return plainCredentials{}, err
		}
	}
	return decryptCredentials(data, passphrase)
}

func runEncryptCommand(cfg Config) error {
	reader := bufio.NewReader(os.Stdin)
	user, password := cfg.User, cfg.Password
	if user != "" && password != "" {
		fmt.Fprint(os.Stderr, "Use camera credentials currently loaded from environment/.env? [Y/n]: ")
		answer, err := reader.ReadString('\n')
		if err != nil {
			return err
		}
		if strings.HasPrefix(strings.ToLower(strings.TrimSpace(answer)), "n") {
			user, password = "", ""
		}
	}
	if user == "" {
		fmt.Fprint(os.Stderr, "Camera user: ")
		line, err := reader.ReadString('\n')
		if err != nil {
			return err
		}
		user = strings.TrimSpace(line)
	}
	if password == "" {
		var err error
		password, err = readSecret(reader, "Camera password: ")
		if err != nil {
			return err
		}
	}
	passphrase, err := readSecret(reader, "New passphrase: ")
	if err != nil {
		return err
	}
	confirm, err := readSecret(reader, "Confirm passphrase: ")
	if err != nil {
		return err
	}
	if passphrase != confirm {
		return errors.New("passphrases do not match")
	}
	fmt.Fprint(os.Stderr, "Web login user [lab]: ")
	webUserLine, err := reader.ReadString('\n')
	if err != nil && webUserLine == "" {
		return err
	}
	webUser := strings.TrimSpace(webUserLine)
	if webUser == "" {
		webUser = "lab"
	}
	webPassword, err := readSecret(reader, "Web login password: ")
	if err != nil {
		return err
	}
	webConfirm, err := readSecret(reader, "Confirm web login password: ")
	if err != nil {
		return err
	}
	if webPassword != webConfirm {
		return errors.New("web login passwords do not match")
	}
	path := credentialsPath()
	creds := plainCredentials{User: user, Password: password, WebUser: webUser, WebPassword: webPassword}
	if err := writeEncryptedCredentials(path, creds, passphrase); err != nil {
		return err
	}
	fmt.Fprintf(os.Stderr, "Wrote encrypted credentials to %s\n", path)
	if info, err := os.Stat(".env"); err == nil && info.Mode().Perm()&0o077 != 0 {
		if err := os.Chmod(".env", 0o600); err == nil {
			fmt.Fprintln(os.Stderr, "Tightened .env permissions to 0600.")
		}
	}
	fmt.Fprintln(os.Stderr, "Remove CAMERA_USER and CAMERA_PASSWORD from .env/env now; the encrypted file takes precedence.")
	return nil
}

func readSecret(reader *bufio.Reader, prompt string) (string, error) {
	fmt.Fprint(os.Stderr, prompt)
	restore := func() {}
	if term, err := os.Stdin.Stat(); err == nil && term.Mode()&os.ModeCharDevice != 0 {
		cmd := exec.Command("stty", "-echo")
		cmd.Stdin = os.Stdin
		if err := cmd.Run(); err == nil {
			restore = func() {
				echo := exec.Command("stty", "echo")
				echo.Stdin = os.Stdin
				_ = echo.Run()
				fmt.Fprintln(os.Stderr)
			}
		}
	}
	line, err := reader.ReadString('\n')
	restore()
	if err != nil && line == "" {
		return "", err
	}
	return strings.TrimRight(line, "\r\n"), nil
}

func pbkdf2SHA256(password, salt []byte, iterations, keyLen int) []byte {
	hashLen := sha256.Size
	blocks := (keyLen + hashLen - 1) / hashLen
	result := make([]byte, 0, blocks*hashLen)
	for block := 1; block <= blocks; block++ {
		mac := hmac.New(sha256.New, password)
		mac.Write(salt)
		var index [4]byte
		binary.BigEndian.PutUint32(index[:], uint32(block))
		mac.Write(index[:])
		u := mac.Sum(nil)
		t := append([]byte(nil), u...)
		for i := 1; i < iterations; i++ {
			mac.Reset()
			mac.Write(u)
			u = mac.Sum(u[:0])
			for j := range t {
				t[j] ^= u[j]
			}
		}
		result = append(result, t...)
	}
	return result[:keyLen]
}
