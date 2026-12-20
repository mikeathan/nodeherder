package utils

import (
	"bytes"
	"strings"
	"testing"
)

type countEmitter struct {
	calls int
}

func (e *countEmitter) Broadcast(string, interface{}) error {
	e.calls++
	return nil
}

func TestRegisterRemoteLoggerHookLogsLegacyWarningAtErrorLevel(t *testing.T) {
	var output bytes.Buffer
	previous := log
	log = newLoggerPair(&output)
	t.Cleanup(func() {
		RemoveRemoteLoggerHook()
		log = previous
	})
	remoteHook.Enabled(false)
	remoteHook.Configure(nil)
	SetLogLevel("error")
	t.Setenv("LOG_STREAM_LEVEL", "warning")

	RegisterRemoteLoggerHook(&countEmitter{})

	if !strings.Contains(output.String(), "LOG_STREAM_LEVEL is ignored") {
		t.Fatalf("startup output = %q, want legacy LOG_STREAM_LEVEL warning", output.String())
	}
}
