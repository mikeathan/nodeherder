package main

import (
	"bufio"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
)

const (
	credentialsVersion = 2
	credentialsAAD     = "camera-lab-credentials-v2"
	minLabPassword     = 10
)

var errSetupRequired = errors.New("run 'go run . setup' once to store the camera login")

// labCredentials is what setup stores. The camera login must be recoverable to
// sign in to the camera; the lab password is only ever compared, so just its
// hash is kept.
type labCredentials struct {
	Host        string       `json:"host"`
	User        string       `json:"user"`
	Password    string       `json:"password"`
	LabPassword passwordHash `json:"labPassword"`
}

type credentialsEnvelope struct {
	Version int    `json:"version"`
	Data    []byte `json:"data"` // nonce and AES-256-GCM ciphertext
}

func credentialsPath() string {
	return envOrDefault("CAMERA_CREDENTIALS_FILE", ".credentials.enc")
}

// credentialsKeyPath keeps the key outside the project folder, so copying,
// committing or backing up the folder never includes both halves.
func credentialsKeyPath() (string, error) {
	if path := os.Getenv("CAMERA_LAB_KEY_FILE"); path != "" {
		return path, nil
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("locate key folder (or set CAMERA_LAB_KEY_FILE): %w", err)
	}
	return filepath.Join(dir, "camera-lab", "key"), nil
}

// readPrivateFile reads an owner-only file, repairing loose permissions.
func readPrivateFile(path string) ([]byte, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if info.Mode().Perm()&0o077 != 0 {
		if err := os.Chmod(path, 0o600); err != nil {
			return nil, fmt.Errorf("%s is readable by other users: %w", path, err)
		}
	}
	return os.ReadFile(path)
}

// writePrivateFile atomically replaces a file that only the owner may read.
func writePrivateFile(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	// CreateTemp creates the file with mode 0600.
	tmp, err := os.CreateTemp(dir, ".camera-lab-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(data)
	if err := errors.Join(err, tmp.Sync(), tmp.Close()); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

func credentialsCipher(key []byte) (cipher.AEAD, error) {
	if len(key) != 32 {
		return nil, errors.New("credential key is damaged; " + errSetupRequired.Error())
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCMWithRandomNonce(block)
}

// saveCredentials encrypts under a fresh key, so an old key file or backup
// cannot open newer credentials.
func saveCredentials(path, keyPath string, creds labCredentials) error {
	key := make([]byte, 32)
	_, _ = rand.Read(key) // never fails; see crypto/rand
	aead, err := credentialsCipher(key)
	if err != nil {
		return err
	}
	plain, err := json.Marshal(creds)
	if err != nil {
		return err
	}
	envelope, err := json.Marshal(credentialsEnvelope{
		Version: credentialsVersion,
		Data:    aead.Seal(nil, nil, plain, []byte(credentialsAAD)),
	})
	if err != nil {
		return err
	}
	if err := writePrivateFile(keyPath, key); err != nil {
		return fmt.Errorf("save credential key: %w", err)
	}
	if err := writePrivateFile(path, envelope); err != nil {
		return fmt.Errorf("save credentials: %w", err)
	}
	return nil
}

// readCredentials returns errSetupRequired when nothing usable was set up yet.
func readCredentials(path, keyPath string) (labCredentials, error) {
	data, err := readPrivateFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return labCredentials{}, errSetupRequired
	}
	if err != nil {
		return labCredentials{}, err
	}
	var envelope credentialsEnvelope
	if err := json.Unmarshal(data, &envelope); err != nil {
		return labCredentials{}, fmt.Errorf("credential file is damaged; %w", errSetupRequired)
	}
	if envelope.Version != credentialsVersion {
		return labCredentials{}, fmt.Errorf("credential file uses the old passphrase format; %w", errSetupRequired)
	}
	key, err := readPrivateFile(keyPath)
	if errors.Is(err, fs.ErrNotExist) {
		return labCredentials{}, fmt.Errorf("credential key %s is missing; %w", keyPath, errSetupRequired)
	}
	if err != nil {
		return labCredentials{}, err
	}
	aead, err := credentialsCipher(key)
	if err != nil {
		return labCredentials{}, err
	}
	plain, err := aead.Open(nil, nil, envelope.Data, []byte(credentialsAAD))
	if err != nil {
		return labCredentials{}, fmt.Errorf("credential file and key do not match; %w", errSetupRequired)
	}
	var creds labCredentials
	if err := json.Unmarshal(plain, &creds); err != nil {
		return labCredentials{}, fmt.Errorf("credential file is damaged; %w", errSetupRequired)
	}
	if creds.User == "" || creds.Password == "" || !creds.LabPassword.valid() {
		return labCredentials{}, fmt.Errorf("credential file is incomplete; %w", errSetupRequired)
	}
	return creds, nil
}

// loadCredentials fills cfg from the stored credentials. On first use in a
// terminal it runs setup, so there is no separate step to remember.
func loadCredentials(cfg *Config, interactive bool) error {
	path := credentialsPath()
	keyPath, err := credentialsKeyPath()
	if err != nil {
		return err
	}
	creds, err := readCredentials(path, keyPath)
	if errors.Is(err, errSetupRequired) && interactive && stdinIsTerminal() {
		fmt.Fprintln(os.Stderr, err)
		if err := runSetup(*cfg, bufio.NewReader(os.Stdin)); err != nil {
			return err
		}
		creds, err = readCredentials(path, keyPath)
	}
	if err != nil {
		return err
	}
	cfg.User, cfg.Password, cfg.LabPassword = creds.User, creds.Password, creds.LabPassword
	if os.Getenv("CAMERA_HOST") == "" && creds.Host != "" {
		cfg.setCameraHost(creds.Host)
	}
	registerSecrets(creds.User, creds.Password)
	return nil
}

// runSetup asks for the camera login and a lab password, checks the login with
// the camera and stores the result. Existing values are offered as defaults.
func runSetup(cfg Config, input *bufio.Reader) error {
	path := credentialsPath()
	keyPath, err := credentialsKeyPath()
	if err != nil {
		return err
	}
	current, err := readCredentials(path, keyPath)
	if err != nil {
		// Older setups kept the login in .env; import it instead of asking again.
		current = labCredentials{User: os.Getenv("CAMERA_USER"), Password: os.Getenv("CAMERA_PASSWORD")}
	}
	if current.Host != "" && os.Getenv("CAMERA_HOST") == "" {
		cfg.setCameraHost(current.Host)
	}

	creds := labCredentials{LabPassword: current.LabPassword}
	for {
		creds.Host = cfg.CameraHost
		// CAMERA_HOST overrides the stored address, so asking would mislead.
		if os.Getenv("CAMERA_HOST") == "" {
			if creds.Host, err = promptLine(input, "Camera address", cfg.CameraHost); err != nil {
				return err
			}
		}
		if creds.User, err = promptLine(input, "Camera username", current.User); err != nil {
			return err
		}
		if creds.Password, err = promptPassword(input, "Camera password", current.Password); err != nil {
			return err
		}
		if creds.User == "" || creds.Password == "" {
			return errors.New("camera username and password are required")
		}
		registerSecrets(creds.User, creds.Password)
		fmt.Fprintln(os.Stderr, "Checking the camera...")
		result := probeRTSPStream(creds.Host, cfg.RTSPPort, cfg.MotionStreamPath, creds.User, creds.Password)
		if result.OK {
			fmt.Fprintln(os.Stderr, "Camera login works.")
			break
		}
		if !result.RequiresAuth {
			fmt.Fprintf(os.Stderr, "Could not check the login (%s); saving it anyway.\n", redactSecrets(result.Error))
			break
		}
		if !stdinIsTerminal() {
			return errors.New("the camera rejected this username or password")
		}
		fmt.Fprintln(os.Stderr, "The camera rejected this username or password. Try again.")
		current.Password = ""
	}

	if err := promptLabPassword(input, &creds.LabPassword); err != nil {
		return err
	}
	if err := saveCredentials(path, keyPath, creds); err != nil {
		return err
	}
	fmt.Fprintf(os.Stderr, "Saved. Key: %s\nThe web page asks only for the lab password. Restart the app if it is running.\n", keyPath)
	removed, err := removeDotEnvCredentials(".env")
	if err != nil {
		return fmt.Errorf("remove the old camera login from .env: %w", err)
	}
	if removed {
		fmt.Fprintln(os.Stderr, "Removed CAMERA_USER and CAMERA_PASSWORD from .env; they are no longer needed.")
	}
	return nil
}

// promptLabPassword sets the password that opens the web page. An empty answer
// keeps the current one or generates a strong one.
func promptLabPassword(input *bufio.Reader, hash *passwordHash) error {
	hint := "Enter to generate one"
	if hash.valid() {
		hint = "Enter to keep the current one"
	}
	for {
		password, err := promptSecret(input, fmt.Sprintf("Lab password for the web page, %d+ characters (%s): ", minLabPassword, hint))
		if err != nil {
			return err
		}
		if password == "" && hash.valid() {
			return nil
		}
		if password == "" {
			password = generatePassword()
			fmt.Fprintf(os.Stderr, "Your lab password, shown only now: %s\n", password)
		} else if len(password) < minLabPassword {
			if !stdinIsTerminal() {
				return fmt.Errorf("lab password needs at least %d characters", minLabPassword)
			}
			fmt.Fprintln(os.Stderr, "Too short.")
			continue
		} else {
			repeated, err := promptSecret(input, "Repeat the lab password: ")
			if err != nil {
				return err
			}
			if repeated != password {
				if !stdinIsTerminal() {
					return errors.New("lab passwords do not match")
				}
				fmt.Fprintln(os.Stderr, "The passwords do not match.")
				continue
			}
		}
		*hash, err = hashPassword(password)
		return err
	}
}

// generatePassword returns 80 random bits in groups that are easy to type.
func generatePassword() string {
	text := strings.ToLower(rand.Text())
	return strings.Join([]string{text[:4], text[4:8], text[8:12], text[12:16]}, "-")
}

// removeDotEnvCredentials deletes the plaintext login that older setups kept in
// .env, leaving every other line unchanged.
func removeDotEnvCredentials(path string) (bool, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	removed := false
	var kept strings.Builder
	for line := range strings.Lines(string(data)) {
		key, _, _ := strings.Cut(line, "=")
		if key = strings.TrimSpace(key); key == "CAMERA_USER" || key == "CAMERA_PASSWORD" {
			removed = true
			continue
		}
		kept.WriteString(line)
	}
	if !removed {
		return false, nil
	}
	return true, writePrivateFile(path, []byte(kept.String()))
}

func promptLine(input *bufio.Reader, label, current string) (string, error) {
	if current != "" {
		label += " [" + current + "]"
	}
	fmt.Fprint(os.Stderr, label+": ")
	line, err := input.ReadString('\n')
	if err != nil && line == "" {
		return "", err
	}
	if line = strings.TrimSpace(line); line == "" {
		return current, nil
	}
	return line, nil
}

func promptPassword(input *bufio.Reader, label, current string) (string, error) {
	if current != "" {
		label += " (Enter to keep the current one)"
	}
	password, err := promptSecret(input, label+": ")
	if password == "" {
		password = current
	}
	return password, err
}

// promptSecret reads a line without showing it on the terminal.
func promptSecret(input *bufio.Reader, prompt string) (string, error) {
	fmt.Fprint(os.Stderr, prompt)
	if stdinIsTerminal() {
		if err := setTerminalEcho(false); err != nil {
			return "", fmt.Errorf("hide password input: %w", err)
		}
		// Ctrl-C at the prompt must not leave the terminal without echo.
		interrupted := make(chan os.Signal, 1)
		signal.Notify(interrupted, os.Interrupt)
		done := make(chan struct{})
		go func() {
			select {
			case <-interrupted:
				_ = setTerminalEcho(true)
				fmt.Fprintln(os.Stderr)
				os.Exit(130)
			case <-done:
			}
		}()
		defer func() {
			signal.Stop(interrupted)
			close(done)
			_ = setTerminalEcho(true)
			fmt.Fprintln(os.Stderr)
		}()
	}
	line, err := input.ReadString('\n')
	if err != nil && line == "" {
		return "", err
	}
	return strings.TrimRight(line, "\r\n"), nil
}

func setTerminalEcho(on bool) error {
	mode := "-echo"
	if on {
		mode = "echo"
	}
	cmd := exec.Command("stty", mode)
	cmd.Stdin = os.Stdin
	return cmd.Run()
}

// stdinIsTerminal is false for services, whose stdin is usually /dev/null.
func stdinIsTerminal() bool {
	info, err := os.Stdin.Stat()
	if err != nil || info.Mode()&os.ModeCharDevice == 0 {
		return false
	}
	cmd := exec.Command("stty", "-g")
	cmd.Stdin = os.Stdin
	return cmd.Run() == nil
}
